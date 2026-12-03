package identity

import "testing"

func TestPasswordStorageAndVerification(t *testing.T) {
	first, err := HashPassword("this is a long test password")
	if err != nil {
		t.Fatal(err)
	}
	second, err := HashPassword("this is a long test password")
	if err != nil {
		t.Fatal(err)
	}
	if first == second || first == "this is a long test password" {
		t.Fatal("password salt was not unique or password was retained")
	}
	if !VerifyPassword(first, "this is a long test password") || VerifyPassword(first, "wrong password") || VerifyPassword("garbage", "this is a long test password") {
		t.Fatal("password verification result was incorrect")
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("short password was accepted")
	}
}
