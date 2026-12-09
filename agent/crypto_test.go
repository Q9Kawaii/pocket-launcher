package main

import (
	"encoding/hex"
	"testing"
)

func TestSpecVector(t *testing.T) {
	K := make([]byte, 32)
	for i := range K {
		K[i] = byte(i)
	}
	if got := b64.EncodeToString(K); got != "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8" {
		t.Fatalf("K encoding: %s", got)
	}
	k := deriveKeys(K)
	if got := b64.EncodeToString(k.pcToken); got != "dMaznjiouaMiI4gxGjaSnDDOMXN3UR_r59XdFPuNb0w" {
		t.Fatalf("pcToken: %s", got)
	}
	if k.deviceID != "iEVbAgbw5NJ-LejbF4_85p8GhbCZu71yvtBeuJoAm9s" {
		t.Fatalf("deviceId: %s", k.deviceID)
	}
	if got := hex.EncodeToString(k.encKey); got != "2329ad52ac6ecc5ec0d96e2be979e550ea89e847c0b212f979b3f24165a555f7" {
		t.Fatalf("encKey: %s", got)
	}
	const wantC = "8z720JZg-5qSPi8RUYY_DKK_t8HBRPawS_KKgSpBE-k7eJyGaMr4qeqvZsoFLpR7__8QgaxqRVal_DQkL2k4woC_80vW7LN5YFMq2bXbYSOx6uCdZ-aDsUm543qyUQ"
	const plain = `{"t":"hello","ts":1700000000000,"mid":"AAAAAAAAAAAAAAAAAAAAAA","from":"phone"}`
	env := envelope{V: 1, N: "BwcHBwcHBwcHBwcH", C: wantC}
	got, err := open(k, env)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != plain {
		t.Fatalf("plaintext: %s", got)
	}
	nonce := make([]byte, 12)
	for i := range nonce {
		nonce[i] = 7
	}
	enc, err := sealWithNonce(k, nonce, []byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	if enc.C != wantC || enc.N != env.N {
		t.Fatalf("encrypt mismatch: %s", enc.C)
	}
}
