package main

import (
	"context"
	"encoding/json"
	"math/rand"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	statusConnected  = "connected"
	statusConnecting = "connecting"
	statusPaused     = "paused"
	statusOffline    = "offline"
)

type session struct {
	k    keys
	conn *websocket.Conn
	ctx  context.Context
}

// Relay maintains the outbound WebSocket to the relay server.
type Relay struct {
	app      *App
	seen     *seenSet
	limiter  rateLimiter
	kick     chan struct{}
	onStatus func()

	mu     sync.Mutex
	sid    string // session id; presses must carry it (replay protection without clocks)
	status string
	cancel context.CancelFunc
	cur    *session
}

func newRelay(app *App) *Relay {
	return &Relay{app: app, seen: newSeenSet(), sid: randomID(), kick: make(chan struct{}, 1), status: statusOffline}
}

func (r *Relay) Status() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status
}

func (r *Relay) setStatus(s string) {
	r.mu.Lock()
	changed := r.status != s
	r.status = s
	r.mu.Unlock()
	if changed && r.onStatus != nil {
		r.onStatus()
	}
}

// Reconnect drops the current connection (if any) and re-reads the config.
func (r *Relay) Reconnect() {
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
	}
	r.mu.Unlock()
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

func wsURL(base string, k keys) (string, error) {
	u, err := url.Parse(strings.TrimRight(base, "/") + "/ws")
	if err != nil {
		return "", err
	}
	q := url.Values{}
	q.Set("id", k.deviceID)
	q.Set("role", "pc")
	q.Set("token", b64.EncodeToString(k.pcToken))
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func jitter(d time.Duration) time.Duration {
	return d + time.Duration(rand.Int63n(int64(d)/2+1))
}

func (r *Relay) Run(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		cfg := r.app.Config()
		if cfg.Paused {
			r.setStatus(statusPaused)
			select {
			case <-r.kick:
			case <-ctx.Done():
			}
			continue
		}
		k, err := cfg.keys()
		if err != nil {
			r.setStatus(statusOffline)
			logf("config key error: %v", err)
			select {
			case <-r.kick:
			case <-ctx.Done():
			case <-time.After(30 * time.Second):
			}
			continue
		}
		r.setStatus(statusConnecting)
		connCtx, cancel := context.WithCancel(ctx)
		r.mu.Lock()
		r.cancel = cancel
		r.mu.Unlock()

		start := time.Now()
		code, err := r.session(connCtx, cfg.Relay, k)
		cancel()
		r.mu.Lock()
		r.cancel = nil
		r.cur = nil
		r.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
		if connCtx.Err() != nil && err == nil {
			// we were asked to reconnect (config change)
			backoff = time.Second
			continue
		}
		r.setStatus(statusOffline)
		if err != nil {
			logf("relay disconnected: %v", err)
		}
		if time.Since(start) > 15*time.Second {
			backoff = time.Second
		}
		delay := jitter(backoff)
		if code == 4000 {
			delay = 30 * time.Second
		}
		if backoff < 60*time.Second {
			backoff *= 2
		}
		select {
		case <-time.After(delay):
		case <-r.kick:
			backoff = time.Second
		case <-ctx.Done():
			return
		}
	}
}

// session runs one connection until it ends. The returned code is the close
// status (or -1).
func (r *Relay) session(ctx context.Context, base string, k keys) (int, error) {
	u, err := wsURL(base, k)
	if err != nil {
		return -1, err
	}
	dctx, dcancel := context.WithTimeout(ctx, 15*time.Second)
	conn, _, err := websocket.Dial(dctx, u, nil)
	dcancel()
	if err != nil {
		if ctx.Err() != nil {
			return -1, nil
		}
		return -1, errString("could not connect to relay")
	}
	defer conn.CloseNow()
	conn.SetReadLimit(16 * 1024)

	s := &session{k: k, conn: conn, ctx: ctx}
	r.mu.Lock()
	r.cur = s
	r.mu.Unlock()
	r.setStatus(statusConnected)
	logf("connected to relay")

	pong := make(chan struct{}, 1)
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			select { // drain stale pong
			case <-pong:
			default:
			}
			wctx, c := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Write(wctx, websocket.MessageText, []byte("ping"))
			c()
			if err != nil {
				conn.CloseNow()
				return
			}
			select {
			case <-pong:
			case <-time.After(10 * time.Second):
				logf("no pong, reconnecting")
				conn.CloseNow()
				return
			case <-ctx.Done():
				return
			}
		}
	}()

	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return -1, nil
			}
			return int(websocket.CloseStatus(err)), err
		}
		if typ != websocket.MessageText {
			continue
		}
		if string(data) == "pong" {
			select {
			case pong <- struct{}{}:
			default:
			}
			continue
		}
		r.handleFrame(s, data)
	}
}

func (r *Relay) handleFrame(s *session, data []byte) {
	var env envelope
	if err := json.Unmarshal(data, &env); err != nil || env.C == "" {
		return // system messages and junk are ignored
	}
	pt, err := open(s.k, env)
	if err != nil {
		logf("dropped frame: decrypt failed")
		return
	}
	var m struct {
		T    string `json:"t"`
		Ts   int64  `json:"ts"`
		Mid  string `json:"mid"`
		From string `json:"from"`
		B    string `json:"b"`
		M    string `json:"m"`
		Sid  string `json:"sid"`
	}
	if err := json.Unmarshal(pt, &m); err != nil || m.From != "phone" || m.Mid == "" {
		logf("dropped frame: bad message")
		return
	}
	// Freshness does not depend on device clocks: every press must carry the
	// current session id (handed out with the button list), and each message id
	// is accepted only once per session.
	if !r.seen.add(m.Mid) {
		logf("dropped frame: replay")
		return
	}
	switch m.T {
	case "hello":
		r.sendButtons(s)
	case "press":
		if m.Sid != r.sessionID() {
			// Unknown or old session: give the phone the current one and ask it to retry.
			r.sendButtons(s)
			r.send(s, "ack", map[string]any{"re": m.Mid, "b": m.B, "ok": false, "err": "Session refreshed", "retry": true, "sid": r.sessionID()})
			return
		}
		go r.handlePress(s, m.Mid, m.B, m.M)
	}
	r.maybeRotate()
}

func (r *Relay) sessionID() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sid
}

// maybeRotate starts a new session once many ids are remembered, so memory stays bounded.
func (r *Relay) maybeRotate() {
	if r.seen.size() < 5000 {
		return
	}
	r.mu.Lock()
	r.sid = randomID()
	r.seen = newSeenSet()
	r.mu.Unlock()
	r.BroadcastButtons()
}

func (r *Relay) handlePress(s *session, mid, id, mode string) {
	var err error
	if !r.limiter.allow() {
		err = errString("Slow down")
	} else {
		err = r.app.pressButton(id, mode)
	}
	ack := map[string]any{"re": mid, "b": id, "ok": err == nil}
	if err != nil {
		ack["err"] = err.Error()
		logf("press %q (%s): failed: %v", id, mode, err)
	} else {
		logf("press %q (%s): ok", id, mode)
	}
	r.send(s, "ack", ack)
}

type errString string

func (e errString) Error() string { return string(e) }

func (r *Relay) send(s *session, t string, fields map[string]any) {
	m := map[string]any{"t": t, "ts": time.Now().UnixMilli(), "mid": randomID(), "from": "pc"}
	for k, v := range fields {
		m[k] = v
	}
	pt, err := json.Marshal(m)
	if err != nil {
		return
	}
	frame, err := seal(s.k, pt)
	if err != nil {
		return
	}
	wctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	if err := s.conn.Write(wctx, websocket.MessageText, frame); err != nil {
		logf("send failed: %v", err)
	}
}

func (r *Relay) sendButtons(s *session) {
	type item struct {
		ID     string `json:"id"`
		Label  string `json:"label"`
		Icon   string `json:"icon"`
		Double bool   `json:"double"`
	}
	list := []item{}
	for _, b := range r.app.Config().Buttons {
		if b.Enabled {
			list = append(list, item{b.ID, b.Label, b.Icon, b.Double != nil})
		}
	}
	r.send(s, "buttons", map[string]any{"list": list, "sid": r.sessionID()})
}

// BroadcastButtons pushes the current button list to the phones.
func (r *Relay) BroadcastButtons() {
	r.mu.Lock()
	s := r.cur
	r.mu.Unlock()
	if s != nil {
		go r.sendButtons(s)
	}
}
