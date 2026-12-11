package auth

import "testing"

func TestPasswords(t *testing.T) {
	h, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if ok, up := CheckPassword(h, "correct horse"); !ok || up {
		t.Fatal("bcrypt hash does not verify")
	}
	if ok, _ := CheckPassword(h, "wrong"); ok {
		t.Fatal("wrong password accepted")
	}
	// Django: make_password("secret123", salt="abcdefghijkl", hasher="pbkdf2_sha256") with 600000 iterations.
	django := "pbkdf2_sha256$600000$abcdefghijkl$WfU80C0H847PRrtFApFe/In+L0VrTyOl5h95+BITyds="
	if ok, up := CheckPassword(django, "secret123"); !ok || !up {
		t.Fatalf("Django hash: ok=%v upgrade=%v", ok, up)
	}
	if ok, _ := CheckPassword(django, "secret124"); ok {
		t.Fatal("wrong password accepted for Django hash")
	}
}
