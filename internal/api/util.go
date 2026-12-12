package api

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strconv"
)

func osHostname() (string, error) { return os.Hostname() }

func itoa(n int) string { return strconv.Itoa(n) }

func methodIs(r *http.Request, m string) bool { return r.Method == m }

// decodeEmpty tolerates an empty body (used by "test saved connection").
func decodeEmpty(r *http.Request, v any) error {
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	return json.Unmarshal(data, v)
}

func fsRead(fsys fs.FS, name string) ([]byte, error) { return fs.ReadFile(fsys, name) }
