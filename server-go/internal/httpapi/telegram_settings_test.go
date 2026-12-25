package httpapi

import "testing"

func TestEditedBotToken(t *testing.T) {
	const current = "123456:ABCDEFGH-wxyz"
	for sent, want := range map[string]string{
		"":                    current,
		maskBotToken(current): current,
		"654321:NEW-token":    "654321:NEW-token",
	} {
		if got := editedBotToken(current, sent); got != want {
			t.Errorf("editedBotToken(%q) = %q, want %q", sent, got, want)
		}
	}
	if got := editedBotToken("", "654321:NEW-token"); got != "654321:NEW-token" {
		t.Errorf("first token = %q", got)
	}
}
