package pbcli

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// holdsSecrets reports a path to a secrets folder or a .env file: as written, and as its links resolve.
// Letter case does not count, because on a Mac and on Windows "Secrets" opens the folder named "secrets".
func holdsSecrets(p string) bool {
	abs, err := filepath.Abs(p)
	if err != nil {
		return true
	}
	paths := []string{abs}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		paths = append(paths, real)
	}
	for _, p := range paths {
		for _, part := range strings.Split(filepath.ToSlash(p), "/") {
			if strings.EqualFold(part, "secrets") || strings.EqualFold(part, ".env") {
				return true
			}
		}
	}
	return false
}

// readGiven reads a file the caller named by its own path, never a secret one.
func readGiven(p string) ([]byte, error) {
	if holdsSecrets(p) {
		return nil, fmt.Errorf("%s: a secrets folder or .env file is never read", p)
	}
	return os.ReadFile(p)
}

// skipSecrets is what a walk returns for an entry it must not enter or list.
func skipSecrets(d fs.DirEntry) (error, bool) {
	if !strings.EqualFold(d.Name(), "secrets") {
		return nil, false
	}
	if d.IsDir() {
		return filepath.SkipDir, true
	}
	return nil, true
}
