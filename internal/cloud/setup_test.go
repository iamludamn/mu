package cloud

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadSetup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mu-sync.json")
	for _, tc := range []struct {
		name, data string
		valid      bool
	}{
		{"valid", `{"server":"https://notes.example.com/","token":"example"}`, true},
		{"remote HTTP", `{"server":"http://notes.example.com","token":"example"}`, false},
		{"invalid token", `{"server":"https://notes.example.com","token":"abc\nxyz"}`, false},
		{"malformed JSON", `{"server":`, false},
		{"oversized JSON", `{"server":"https://notes.example.com","token":"` + strings.Repeat("x", 8192) + `"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			client, token, err := ReadSetup(path)
			if tc.valid {
				if err != nil || client.Endpoint != "https://notes.example.com" || token != "example" {
					t.Fatalf("valid setup rejected: %v", err)
				}
			} else if err == nil || client != nil || token != "" {
				t.Fatal("invalid setup accepted")
			}
		})
	}
}
