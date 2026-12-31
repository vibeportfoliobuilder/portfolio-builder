package pbcli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// No spelling of a path, no data folder and no link reaches the secrets folder or a .env file. On a Mac
// and on Windows "Secrets" opens the folder named "secrets", so the test writes the folder under the name it asks for.
func TestNoPathReachesTheSecrets(t *testing.T) {
	const hidden = "obviously-fake-value"
	repo := t.TempDir()
	data := filepath.Join(repo, "data")
	writeData(t, data, map[string]string{"secrets/keys.yaml": "k: " + hidden + "\n", "secrets/keys.md": "## Summary\n" + hidden + "\n",
		"secrets/deep/x.yaml": "k: " + hidden + "\n", "secrets.yaml": "k: open\n", "runs/2031-01-05/secrets/x.yaml": "k: " + hidden + "\n", ".env": "K=" + hidden + "\n"})
	if err := os.WriteFile(filepath.Join(repo, ".env"), []byte("KEY="+hidden+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(data, "Secrets")); err != nil { // a file system that tells the two names apart
		writeData(t, data, map[string]string{"Secrets/keys.yaml": "k: " + hidden + "\n", "SECRETS/keys.md": "## Summary\n" + hidden + "\n"})
	}
	link := filepath.Join(data, "link")
	linked := os.Symlink(filepath.Join(data, "secrets"), link) == nil
	for _, tc := range [][]string{
		{data, "get", "secrets/keys.yaml"}, {data, "get", "Secrets/keys.yaml", "k"}, {data, "get", "SECRETS/keys.yaml"}, {data, "get", "stocks/../Secrets/keys.yaml"},
		{data, "get", "secrets/deep/x.yaml"}, {data, "get", "runs/2031-01-05/secrets/x.yaml"}, {data, "get", ".env"}, {data, "get", "link/keys.yaml"},
		{filepath.Join(data, "secrets"), "get", "keys.yaml"}, {filepath.Join(data, "Secrets"), "get", "keys.yaml"}, {filepath.Join(data, "secrets", "deep"), "get", "x.yaml"},
		{link, "get", "keys.yaml"}, {repo, "get", "data/secrets/keys.yaml"}, {repo, "get", "data/Secrets/keys.yaml"}, {repo, "get", ".env"}, {repo, "get", ".ENV"},
		{data, "run", "section", "secrets/keys.md", "--summary"}, {data, "run", "section", "SECRETS/keys.md", "--summary"}, {data, "run", "section", "link/keys.md", "--summary"},
		{filepath.Join(data, "Secrets"), "run", "section", "keys.md", "--summary"}, {repo, "run", "section", "data/Secrets/keys.md", "--summary"},
		{data, "portfolio", "check", filepath.Join(data, "Secrets", "keys.yaml")}, {data, "portfolio", "solve", filepath.Join(data, "secrets", "keys.yaml")},
		{data, "scenario", "--file", filepath.Join(data, "secrets", "keys.yaml")}, {data, "implied", "TDDD", "--scenarios", filepath.Join(data, "secrets", "keys.yaml")},
		{data, "peers", "TDDD", "--file", filepath.Join(data, "Secrets", "keys.yaml")}, {data, "watchlist", "from-picks", filepath.Join(repo, ".env")},
		{data, "final", "from-file", filepath.Join(data, "secrets", "keys.yaml")},
	} {
		if !linked && strings.Contains(strings.Join(tc, " "), "link") {
			continue
		}
		out, err := runAny(t, tc[0], tc[1:]...)
		if err == nil || !strings.Contains(err.Error(), "never read") || strings.Contains(out+err.Error(), hidden) {
			t.Errorf("%q: %v\n%s", tc, err, out)
		}
	}
	// A name that only looks alike is an ordinary file.
	if out := run(t, data, "get", "secrets.yaml"); !strings.Contains(out, "open") {
		t.Errorf("%s", out)
	}
	// Nor does an address noted in a secrets file count as a source pb fetch-url may open.
	for _, p := range (&env{data: data}).dataFiles() {
		if strings.Contains(strings.ToLower(p), "secrets"+string(filepath.Separator)) {
			t.Errorf("%s is listed", p)
		}
	}
}
