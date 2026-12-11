package secret

import "testing"

func TestRoundTrip(t *testing.T) {
	b, err := New("IcBAMfaCjiVrVuGCZ07aC4bRN0Rb0Nu1dBUz9mEL6uI=")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := b.Encrypt("CMC123")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := b.Decrypt(tok); err != nil || got != "CMC123" {
		t.Fatalf("got %q, %v", got, err)
	}
	other, _ := New("bWFrZS10aGlzLWEtcmVhbC1rZXktMzItYnl0ZXMhIT0=")
	if _, err := other.Decrypt(tok); err == nil {
		t.Fatal("decrypted with the wrong key")
	}
}
