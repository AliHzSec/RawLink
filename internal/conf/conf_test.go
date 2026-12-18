package conf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testTail = `
log:
  level: "error"
network:
  interface: "lo"
  ipv4:
    addr: "127.0.0.1:%PORT%"
    router_mac: "aa:bb:cc:dd:ee:ff"
transport:
  protocol: "kcp"
  conn: %CONN%
  kcp:
    key: "test-key"
`

func load(t *testing.T, head, port, conn string) error {
	t.Helper()
	body := head + strings.NewReplacer("%PORT%", port, "%CONN%", conn).Replace(testTail)
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadFromFile(path)
	return err
}

func TestReverseConfigValidation(t *testing.T) {
	cases := []struct {
		name, head, port, conn, wantErr string
	}{
		{
			name: "reverse server dials client",
			head: "role: server\nreverse: true\nclient:\n  addr: \"127.0.0.1:9998\"\n",
			port: "0", conn: "4",
		},
		{
			name: "reverse server requires client address",
			head: "role: server\nreverse: true\n",
			port: "0", conn: "1", wantErr: "client address is required",
		},
		{
			name: "reverse server with fixed port allows one connection",
			head: "role: server\nreverse: true\nclient:\n  addr: \"127.0.0.1:9998\"\n",
			port: "5000", conn: "2", wantErr: "only one connection",
		},
		{
			name: "reverse client listens",
			head: "role: client\nreverse: true\nlisten:\n  addr: \":9998\"\nforward:\n  - listen: \"127.0.0.1:2083\"\n    target: \"127.0.0.1:1194\"\n    protocol: tcp\n",
			port: "9998", conn: "1",
		},
		{
			name: "reverse client port must match listen",
			head: "role: client\nreverse: true\nlisten:\n  addr: \":9998\"\n",
			port: "0", conn: "1", wantErr: "must match listen port",
		},
		{
			name: "reverse client forward port must not collide with tunnel port",
			head: "role: client\nreverse: true\nlisten:\n  addr: \":9998\"\nforward:\n  - listen: \"127.0.0.1:9998\"\n    target: \"127.0.0.1:1194\"\n    protocol: tcp\n",
			port: "9998", conn: "1", wantErr: "conflicts with the tunnel listen port",
		},
		{
			name: "normal client still requires server address",
			head: "role: client\n",
			port: "0", conn: "1", wantErr: "server address is required",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := load(t, tc.head, tc.port, tc.conn)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("got %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
}
