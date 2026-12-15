package main

import "testing"

func TestBuildRequestSenderFields(t *testing.T) {
	tests := []struct {
		name     string
		flags    []string
		wantFrom string
		wantName string
	}{
		{
			name:     "from and nickname short flag",
			flags:    []string{"-k", "key", "-f", "sender@example.com", "-n", "Sender Name", "-r", "to@example.com", "-s", "Subject", "-t", "Body"},
			wantFrom: "sender@example.com",
			wantName: "Sender Name",
		},
		{
			name:     "nickname long flag",
			flags:    []string{"-k", "key", "--nickname", "Sender Name", "-r", "to@example.com", "-s", "Subject", "-t", "Body"},
			wantName: "Sender Name",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			opts, err := parseArgs(test.flags)
			if err != nil {
				t.Fatalf("parseArgs() error = %v", err)
			}

			req, err := buildRequest(opts)
			if err != nil {
				t.Fatalf("buildRequest() error = %v", err)
			}
			if req.From != test.wantFrom {
				t.Errorf("From = %q, want %q", req.From, test.wantFrom)
			}
			if req.Nickname != test.wantName {
				t.Errorf("Nickname = %q, want %q", req.Nickname, test.wantName)
			}
		})
	}
}
