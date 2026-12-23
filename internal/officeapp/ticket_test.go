package officeapp

import "testing"

func TestTicketRoundTrip(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	token, err := signTicket(secret, ticketPayload{Path: "/vol1/demo.docx", Name: "demo.docx", UID: "1000"})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := verifyTicket(secret, token)
	if !ok {
		t.Fatal("expected valid ticket")
	}
	if got.Path != "/vol1/demo.docx" || got.Name != "demo.docx" {
		t.Fatalf("unexpected payload: %+v", got)
	}
	if _, ok := verifyTicket(secret, token+"x"); ok {
		t.Fatal("tampered ticket should fail")
	}
}

func TestSanitizeUserPath(t *testing.T) {
	got, err := sanitizeUserPath("/vol1/1000/docs/a.docx")
	if err != nil {
		t.Fatal(err)
	}
	if got != "/vol1/1000/docs/a.docx" {
		t.Fatalf("got %s", got)
	}
	if _, err := sanitizeUserPath("/etc/passwd"); err == nil {
		t.Fatal("expected reject")
	}
	if _, err := sanitizeUserPath("/vol1/../etc/passwd"); err == nil {
		t.Fatal("expected reject traversal")
	}
}
