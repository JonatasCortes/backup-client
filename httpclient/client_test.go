package httpclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// testCredential has the right shape (ID:key) but is not a real credential.
const testCredential = "m_3f9a1c7e5b2d4a60:b3f1c2d4e5f60718293a4b5c6d7e8f90"

// Hashes of the examples of docs/protocol.md: "test", "hello" and "".
const (
	hashTest  = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	hashHello = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	hashEmpty = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

// newTestClient starts a fake server that runs h and returns a Client
// pointed at it. The server is closed when the test ends.
func newTestClient(t *testing.T, h http.Handler) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return NewClient(srv.URL, testCredential, nil), srv
}

// seenRequest is what the fake server saw in one request.
type seenRequest struct {
	method      string
	escapedPath string
	query       url.Values
	auth        string
	contentType string
	body        string
}

// requestLog records the requests received by the handler it creates.
type requestLog struct {
	mu   sync.Mutex
	reqs []seenRequest
}

// answer returns a handler that records each request and answers it with the
// given status and JSON body (no body for 204).
func (l *requestLog) answer(status int, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sb strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := r.Body.Read(buf)
			sb.Write(buf[:n])
			if err != nil {
				break
			}
		}
		l.mu.Lock()
		l.reqs = append(l.reqs, seenRequest{
			method:      r.Method,
			escapedPath: r.URL.EscapedPath(),
			query:       r.URL.Query(),
			auth:        r.Header.Get("Authorization"),
			contentType: r.Header.Get("Content-Type"),
			body:        sb.String(),
		})
		l.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if status != http.StatusNoContent {
			w.Write([]byte(body))
		}
	})
}

// only returns the single request that was recorded.
func (l *requestLog) only(t *testing.T) seenRequest {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.reqs) != 1 {
		t.Fatalf("server received %d requests, want 1", len(l.reqs))
	}
	return l.reqs[0]
}

// startLoggedClient starts a fake server that answers with status and body
// and records the requests.
func startLoggedClient(t *testing.T, status int, body string) (*Client, *requestLog) {
	t.Helper()
	log := &requestLog{}
	c, _ := newTestClient(t, log.answer(status, body))
	return c, log
}

// wantAPIError checks that err holds an *APIError with the status and code.
func wantAPIError(t *testing.T, err error, status int, code string) {
	t.Helper()
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v (%T), want an *APIError", err, err)
	}
	if apiErr.Status != status || apiErr.Code != code {
		t.Errorf("APIError = {Status: %d, Code: %q}, want {Status: %d, Code: %q}",
			apiErr.Status, apiErr.Code, status, code)
	}
}

// wantNoSecrets checks that the text of err shows neither the credential nor
// the Authorization scheme.
func wantNoSecrets(t *testing.T, err error) {
	t.Helper()
	text := err.Error()
	if strings.Contains(text, testCredential) || strings.Contains(text, "b3f1c2d4e5f60718") || strings.Contains(text, "Member") {
		t.Errorf("error text exposes a secret: %q", text)
	}
}

// route is one of the five routes, called with fixed arguments.
type route struct {
	name   string
	method string
	path   string
	status int    // success status
	resp   string // a valid success body
	badOK  int    // a 2xx status that is not the expected one
	call   func(ctx context.Context, c *Client) error
}

func routes() []route {
	return []route{
		{"Propose", "POST", "/v1/backup/propose", 200, `{"missing":[]}`, 201,
			func(ctx context.Context, c *Client) error { _, err := c.Propose(ctx, []string{hashTest}); return err }},
		{"CreateSnapshot", "POST", "/v1/snapshots", 201, `{"snapshot_id":"snap_1","created_at":"2026-10-15T11:35:00Z"}`, 200,
			func(ctx context.Context, c *Client) error {
				_, err := c.CreateSnapshot(ctx, CreateSnapshotRequest{FolderName: "x"})
				return err
			}},
		{"ListSnapshots", "GET", "/v1/snapshots", 200, `{"snapshots":[]}`, 201,
			func(ctx context.Context, c *Client) error { _, err := c.ListSnapshots(ctx, ""); return err }},
		{"GetSnapshot", "GET", "/v1/snapshots/snap_1", 200, `{"snapshot_id":"snap_1","files":[]}`, 201,
			func(ctx context.Context, c *Client) error { _, err := c.GetSnapshot(ctx, "snap_1"); return err }},
		{"DeleteSnapshot", "DELETE", "/v1/snapshots/snap_1", 204, ``, 200,
			func(ctx context.Context, c *Client) error { return c.DeleteSnapshot(ctx, "snap_1") }},
	}
}

func TestEveryRouteSendsMethodPathAndAuthorization(t *testing.T) {
	for _, rt := range routes() {
		t.Run(rt.name, func(t *testing.T) {
			c, log := startLoggedClient(t, rt.status, rt.resp)
			if err := rt.call(context.Background(), c); err != nil {
				t.Fatalf("%s returned error: %v", rt.name, err)
			}
			got := log.only(t)
			if got.method != rt.method || got.escapedPath != rt.path {
				t.Errorf("request = %s %s, want %s %s", got.method, got.escapedPath, rt.method, rt.path)
			}
			if want := "Member " + testCredential; got.auth != want {
				t.Errorf("Authorization header is not %q", "Member <testCredential>")
			}
			if wantJSON := rt.method == "POST"; (got.contentType == "application/json") != wantJSON {
				t.Errorf("Content-Type = %q, want JSON = %v", got.contentType, wantJSON)
			}
		})
	}
}

func TestPropose(t *testing.T) {
	t.Run("two hashes, one missing", func(t *testing.T) {
		c, log := startLoggedClient(t, 200, `{"missing":["`+hashHello+`"]}`)
		got, err := c.Propose(context.Background(), []string{hashTest, hashHello})
		if err != nil {
			t.Fatalf("Propose returned error: %v", err)
		}
		wantBody := `{"hashes":["` + hashTest + `","` + hashHello + `"]}`
		if body := log.only(t).body; body != wantBody {
			t.Errorf("body = %s, want %s", body, wantBody)
		}
		if want := []string{hashHello}; !reflect.DeepEqual(got, want) {
			t.Errorf("missing = %v, want %v", got, want)
		}
	})

	t.Run("nil hashes are sent as an empty list", func(t *testing.T) {
		c, log := startLoggedClient(t, 200, `{"missing":[]}`)
		if _, err := c.Propose(context.Background(), nil); err != nil {
			t.Fatalf("Propose returned error: %v", err)
		}
		body := log.only(t).body
		if !strings.Contains(body, `"hashes":[]`) || strings.Contains(body, "null") {
			t.Errorf("body = %s, want \"hashes\":[] and no null", body)
		}
	})

	empties := []struct{ name, resp string }{
		{"empty list", `{"missing":[]}`},
		{"null", `{"missing":null}`},
		{"absent field", `{}`},
	}
	for _, tt := range empties {
		t.Run("missing as "+tt.name, func(t *testing.T) {
			c, _ := startLoggedClient(t, 200, tt.resp)
			got, err := c.Propose(context.Background(), []string{hashTest})
			if err != nil {
				t.Fatalf("Propose returned error: %v", err)
			}
			if got == nil || len(got) != 0 {
				t.Errorf("missing = %#v, want an empty non-nil list", got)
			}
		})
	}
}

func TestCreateSnapshot(t *testing.T) {
	brt := time.FixedZone("BRT", -3*3600)

	t.Run("protocol example with a time zone other than UTC", func(t *testing.T) {
		c, log := startLoggedClient(t, 201, `{"snapshot_id":"snap_3","created_at":"2026-10-15T11:35:00Z"}`)
		req := CreateSnapshotRequest{
			FolderName: "Projetos_Faculdade",
			Label:      "Entrega parcial",
			Files: []FileEntry{
				{Path: "docs/trabalho.txt", Size: 4, ModTime: time.Date(2026, 10, 15, 7, 30, 0, 0, brt), Hash: hashTest},
				{Path: "notas.txt", Size: 5, ModTime: time.Date(2026, 10, 14, 6, 0, 0, 0, brt), Hash: hashHello},
				{Path: "vazio.txt", Size: 0, ModTime: time.Date(2026, 10, 13, 5, 0, 0, 0, brt), Hash: hashEmpty},
			},
		}
		got, err := c.CreateSnapshot(context.Background(), req)
		if err != nil {
			t.Fatalf("CreateSnapshot returned error: %v", err)
		}

		var sent struct {
			FolderName string `json:"folder_name"`
			Label      string `json:"label"`
			Files      []struct {
				Path    string `json:"path"`
				Size    int64  `json:"size"`
				ModTime string `json:"mod_time"`
				Hash    string `json:"hash"`
			} `json:"files"`
		}
		if err := json.Unmarshal([]byte(log.only(t).body), &sent); err != nil {
			t.Fatalf("body is not valid JSON: %v", err)
		}
		if sent.FolderName != "Projetos_Faculdade" || sent.Label != "Entrega parcial" || len(sent.Files) != 3 {
			t.Fatalf("body = %+v", sent)
		}
		wantTimes := []string{"2026-10-15T10:30:00Z", "2026-10-14T09:00:00Z", "2026-10-13T08:00:00Z"}
		for i, f := range sent.Files {
			if !strings.HasSuffix(f.ModTime, "Z") || f.ModTime != wantTimes[i] {
				t.Errorf("files[%d].mod_time = %q, want %q", i, f.ModTime, wantTimes[i])
			}
			if f.Path != req.Files[i].Path || f.Size != req.Files[i].Size || f.Hash != req.Files[i].Hash {
				t.Errorf("files[%d] = %+v, want the data of %+v", i, f, req.Files[i])
			}
		}

		if got.SnapshotID != "snap_3" || !got.CreatedAt.Equal(time.Date(2026, 10, 15, 11, 35, 0, 0, time.UTC)) {
			t.Errorf("answer = %+v", got)
		}
	})

	t.Run("empty label and nil files", func(t *testing.T) {
		c, log := startLoggedClient(t, 201, `{"snapshot_id":"snap_1","created_at":"2026-10-15T11:35:00Z"}`)
		if _, err := c.CreateSnapshot(context.Background(), CreateSnapshotRequest{FolderName: "x"}); err != nil {
			t.Fatalf("CreateSnapshot returned error: %v", err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(log.only(t).body), &fields); err != nil {
			t.Fatalf("body is not valid JSON: %v", err)
		}
		if _, ok := fields["label"]; ok {
			t.Error("body has a label field, want none")
		}
		if got := string(fields["files"]); got != "[]" {
			t.Errorf("files = %s, want []", got)
		}
	})
}

func TestListSnapshots(t *testing.T) {
	// The example of docs/protocol.md, with an unknown field added.
	const protocolExample = `{"snapshots":[{"snapshot_id":"snap_3","folder_name":"Projetos_Faculdade","label":"Entrega parcial",` +
		`"created_at":"2026-10-15T11:35:00Z","file_count":3,"total_size":9,"unknown_field":"ignored"}]}`

	t.Run("empty folder sends no folder", func(t *testing.T) {
		c, log := startLoggedClient(t, 200, protocolExample)
		if _, err := c.ListSnapshots(context.Background(), ""); err != nil {
			t.Fatalf("ListSnapshots returned error: %v", err)
		}
		if q := log.only(t).query; q.Has("folder") {
			t.Errorf("query = %v, want no folder", q)
		}
	})

	t.Run("folder with spaces and accents", func(t *testing.T) {
		const folder = "Projetos Faculdade ção"
		c, log := startLoggedClient(t, 200, protocolExample)
		if _, err := c.ListSnapshots(context.Background(), folder); err != nil {
			t.Fatalf("ListSnapshots returned error: %v", err)
		}
		if got := log.only(t).query.Get("folder"); got != folder {
			t.Errorf("folder = %q, want %q", got, folder)
		}
	})

	empties := []struct{ name, resp string }{
		{"empty list", `{"snapshots":[]}`},
		{"null", `{"snapshots":null}`},
	}
	for _, tt := range empties {
		t.Run("snapshots as "+tt.name, func(t *testing.T) {
			c, _ := startLoggedClient(t, 200, tt.resp)
			got, err := c.ListSnapshots(context.Background(), "")
			if err != nil {
				t.Fatalf("ListSnapshots returned error: %v", err)
			}
			if got == nil || len(got) != 0 {
				t.Errorf("got %#v, want an empty non-nil list", got)
			}
		})
	}

	t.Run("protocol example with an unknown field", func(t *testing.T) {
		c, _ := startLoggedClient(t, 200, protocolExample)
		got, err := c.ListSnapshots(context.Background(), "")
		if err != nil {
			t.Fatalf("ListSnapshots returned error: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("got %d snapshots, want 1", len(got))
		}
		s := got[0]
		if s.SnapshotID != "snap_3" || s.FolderName != "Projetos_Faculdade" || s.Label != "Entrega parcial" ||
			s.FileCount != 3 || s.TotalSize != 9 ||
			!s.CreatedAt.Equal(time.Date(2026, 10, 15, 11, 35, 0, 0, time.UTC)) {
			t.Errorf("got %+v", s)
		}
	})
}

func TestGetSnapshot(t *testing.T) {
	t.Run("snap_3 with three files", func(t *testing.T) {
		resp := `{"snapshot_id":"snap_3","folder_name":"Projetos_Faculdade","label":"Entrega parcial",` +
			`"created_at":"2026-10-15T11:35:00Z","files":[` +
			`{"path":"docs/trabalho.txt","size":4,"mod_time":"2026-10-15T10:30:00Z","hash":"` + hashTest + `"},` +
			`{"path":"notas.txt","size":5,"mod_time":"2026-10-14T09:00:00Z","hash":"` + hashHello + `"},` +
			`{"path":"vazio.txt","size":0,"mod_time":"2026-10-13T08:00:00Z","hash":"` + hashEmpty + `"}]}`
		c, log := startLoggedClient(t, 200, resp)
		got, err := c.GetSnapshot(context.Background(), "snap_3")
		if err != nil {
			t.Fatalf("GetSnapshot returned error: %v", err)
		}
		if p := log.only(t).escapedPath; p != "/v1/snapshots/snap_3" {
			t.Errorf("path = %q, want %q", p, "/v1/snapshots/snap_3")
		}
		if got.SnapshotID != "snap_3" || got.FolderName != "Projetos_Faculdade" || got.Label != "Entrega parcial" {
			t.Errorf("got %+v", got)
		}
		wantFiles := []struct {
			path, hash string
			size       int64
			mod        time.Time
		}{
			{"docs/trabalho.txt", hashTest, 4, time.Date(2026, 10, 15, 10, 30, 0, 0, time.UTC)},
			{"notas.txt", hashHello, 5, time.Date(2026, 10, 14, 9, 0, 0, 0, time.UTC)},
			{"vazio.txt", hashEmpty, 0, time.Date(2026, 10, 13, 8, 0, 0, 0, time.UTC)},
		}
		if len(got.Files) != len(wantFiles) {
			t.Fatalf("got %d files, want %d", len(got.Files), len(wantFiles))
		}
		for i, w := range wantFiles {
			f := got.Files[i]
			if f.Path != w.path || f.Hash != w.hash || f.Size != w.size || !f.ModTime.Equal(w.mod) {
				t.Errorf("files[%d] = %+v, want %+v", i, f, w)
			}
		}
	})

	t.Run("absent files is an empty list", func(t *testing.T) {
		c, _ := startLoggedClient(t, 200, `{"snapshot_id":"snap_3"}`)
		got, err := c.GetSnapshot(context.Background(), "snap_3")
		if err != nil {
			t.Fatalf("GetSnapshot returned error: %v", err)
		}
		if got.Files == nil || len(got.Files) != 0 {
			t.Errorf("Files = %#v, want an empty non-nil list", got.Files)
		}
	})
}

func TestSnapshotIDIsEscaped(t *testing.T) {
	const id = "snap 1/../x"
	const want = "/v1/snapshots/snap%201%2F..%2Fx"

	t.Run("GetSnapshot", func(t *testing.T) {
		c, log := startLoggedClient(t, 200, `{}`)
		if _, err := c.GetSnapshot(context.Background(), id); err != nil {
			t.Fatalf("GetSnapshot returned error: %v", err)
		}
		if got := log.only(t).escapedPath; got != want {
			t.Errorf("EscapedPath = %q, want %q", got, want)
		}
	})
	t.Run("DeleteSnapshot", func(t *testing.T) {
		c, log := startLoggedClient(t, 204, ``)
		if err := c.DeleteSnapshot(context.Background(), id); err != nil {
			t.Fatalf("DeleteSnapshot returned error: %v", err)
		}
		if got := log.only(t).escapedPath; got != want {
			t.Errorf("EscapedPath = %q, want %q", got, want)
		}
	})
}

func TestDeleteSnapshot(t *testing.T) {
	c, _ := startLoggedClient(t, 204, ``)
	if err := c.DeleteSnapshot(context.Background(), "snap_2"); err != nil {
		t.Errorf("DeleteSnapshot returned error: %v", err)
	}
}

func TestServerErrorCodes(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		wantCode string
	}{
		{"unauthorized", 401, CodeUnauthorized},
		{"invalid request", 400, CodeInvalidRequest},
		{"invalid hash", 400, CodeInvalidHash},
		{"not found", 404, CodeNotFound},
		{"missing blobs", 409, CodeMissingBlobs},
		{"internal error", 500, CodeInternalError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := `{"error":"` + tt.wantCode + `","message":"a message that is never used"}`
			c, _ := startLoggedClient(t, tt.status, body)
			_, err := c.GetSnapshot(context.Background(), "snap_3")
			wantAPIError(t, err, tt.status, tt.wantCode)
			wantNoSecrets(t, err)
		})
	}
}

func TestResponsesOutsideTheProtocol(t *testing.T) {
	t.Run("502 with an HTML body", func(t *testing.T) {
		c, _ := startLoggedClient(t, 502, `<html><body>Bad Gateway</body></html>`)
		_, err := c.ListSnapshots(context.Background(), "")
		wantAPIError(t, err, 502, "")
		wantNoSecrets(t, err)
	})

	t.Run("200 with a body that is not JSON", func(t *testing.T) {
		for _, rt := range routes() {
			if rt.status == 204 {
				continue // DeleteSnapshot has no body to decode
			}
			t.Run(rt.name, func(t *testing.T) {
				c, _ := startLoggedClient(t, rt.status, `this is not JSON`)
				err := rt.call(context.Background(), c)
				if err == nil {
					t.Fatal("error = nil, want a decoding error")
				}
				if !strings.HasPrefix(err.Error(), "decoding server response") {
					t.Errorf("error = %q, want the prefix %q", err, "decoding server response")
				}
				var apiErr *APIError
				if errors.As(err, &apiErr) {
					t.Errorf("error is an *APIError (%v), want only a decoding error", apiErr)
				}
				wantNoSecrets(t, err)
			})
		}
	})

	t.Run("unexpected 2xx status", func(t *testing.T) {
		for _, rt := range routes() {
			t.Run(rt.name, func(t *testing.T) {
				c, _ := startLoggedClient(t, rt.badOK, `{}`)
				err := rt.call(context.Background(), c)
				wantAPIError(t, err, rt.badOK, "")
				wantNoSecrets(t, err)
			})
		}
	})
}

func TestServerClosed(t *testing.T) {
	c, srv := newTestClient(t, http.NotFoundHandler())
	srv.Close()

	for _, rt := range routes() {
		t.Run(rt.name, func(t *testing.T) {
			err := rt.call(context.Background(), c)
			var connErr *ConnectError
			if !errors.As(err, &connErr) {
				t.Fatalf("error = %v (%T), want a *ConnectError", err, err)
			}
			if connErr.Server != srv.URL {
				t.Errorf("Server = %q, want %q", connErr.Server, srv.URL)
			}
			if !strings.HasPrefix(err.Error(), "cannot reach the server at "+srv.URL) {
				t.Errorf("error = %q, want the prefix %q", err, "cannot reach the server at "+srv.URL)
			}
			wantNoSecrets(t, err)
		})
	}
}

func TestCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	for _, rt := range routes() {
		t.Run(rt.name, func(t *testing.T) {
			c, _ := startLoggedClient(t, rt.status, rt.resp)
			err := rt.call(ctx, c)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
			var connErr *ConnectError
			if errors.As(err, &connErr) {
				t.Errorf("error is a *ConnectError (%v), want only the context error", connErr)
			}
			wantNoSecrets(t, err)
		})
	}
}

func TestPutBlob(t *testing.T) {
	const hash = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	const emptyHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

	t.Run("uploads a blob", func(t *testing.T) {
		c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPut || r.URL.Path != "/v1/blobs/"+hash {
				t.Errorf("request = %s %s, want PUT /v1/blobs/%s", r.Method, r.URL.Path, hash)
			}
			if r.Header.Get("Authorization") != "Member "+testCredential {
				t.Error("unexpected Authorization header")
			}
			if got := r.Header.Get("Content-Type"); got != "application/octet-stream" {
				t.Errorf("Content-Type = %q, want application/octet-stream", got)
			}
			if r.ContentLength != 5 {
				t.Errorf("ContentLength = %d, want 5", r.ContentLength)
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("reading request body: %v", err)
			}
			if string(body) != "hello" {
				t.Errorf("body = %q, want %q", body, "hello")
			}
			w.WriteHeader(http.StatusCreated)
		}))

		if err := c.PutBlob(context.Background(), hash, strings.NewReader("hello"), 5); err != nil {
			t.Fatalf("PutBlob() error = %v, want nil", err)
		}
	})

	t.Run("uploads an empty file", func(t *testing.T) {
		f, err := os.Create(filepath.Join(t.TempDir(), "empty"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()

		c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPut || r.URL.Path != "/v1/blobs/"+emptyHash {
				t.Errorf("request = %s %s, want PUT /v1/blobs/%s", r.Method, r.URL.Path, emptyHash)
			}
			if r.ContentLength != 0 {
				t.Errorf("ContentLength = %d, want 0", r.ContentLength)
			}
			if len(r.TransferEncoding) != 0 {
				t.Errorf("TransferEncoding = %v, want none (body must not be chunked)", r.TransferEncoding)
			}
			if body, _ := io.ReadAll(r.Body); len(body) != 0 {
				t.Errorf("body has %d bytes, want 0", len(body))
			}
			w.WriteHeader(http.StatusCreated)
		}))

		if err := c.PutBlob(context.Background(), emptyHash, f, 0); err != nil {
			t.Fatalf("PutBlob() error = %v, want nil", err)
		}
	})

	errorTests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"invalid hash", http.StatusBadRequest, `{"error":"INVALID_HASH","message":"hash mismatch"}`, "INVALID_HASH"},
		{"unauthorized", http.StatusUnauthorized, `{"error":"UNAUTHORIZED","message":"unauthorized"}`, "UNAUTHORIZED"},
	}
	for _, tt := range errorTests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				w.Write([]byte(tt.body))
			}))

			err := c.PutBlob(context.Background(), hash, strings.NewReader("hello"), 5)
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("PutBlob() error = %v, want *APIError", err)
			}
			if string(apiErr.Code) != tt.code {
				t.Errorf("Code = %q, want %q", apiErr.Code, tt.code)
			}
		})
	}

	t.Run("canceled while sending", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		pr, pw := io.Pipe()
		t.Cleanup(func() {
			pr.Close()
			pw.Close()
		})
		go pw.Write([]byte("hel"))

		received := make(chan struct{})
		c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			buf := make([]byte, 3)
			if _, err := io.ReadFull(r.Body, buf); err == nil {
				close(received)
			}
			io.Copy(io.Discard, r.Body)
		}))
		go func() {
			select {
			case <-received:
				cancel()
				pw.CloseWithError(ctx.Err())
			case <-ctx.Done():
			}
		}()

		done := make(chan error, 1)
		go func() { done <- c.PutBlob(ctx, hash, pr, 5) }()

		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("PutBlob() error = %v, want context.Canceled", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("PutBlob did not return after the context was canceled")
		}
	})

	t.Run("errors do not leak the credential", func(t *testing.T) {
		key := strings.Split(testCredential, ":")[1]
		tests := []struct {
			name        string
			handler     http.HandlerFunc
			closeServer bool
		}{
			{"unauthorized", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
				w.Write([]byte(`{"error":"UNAUTHORIZED","message":"unauthorized"}`))
			}, false},
			{"invalid hash", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte(`{"error":"INVALID_HASH","message":"hash mismatch"}`))
			}, false},
			{"response outside the protocol", func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "bad gateway", http.StatusBadGateway)
			}, false},
			{"server unreachable", func(w http.ResponseWriter, r *http.Request) {}, true},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				c, srv := newTestClient(t, tt.handler)
				if tt.closeServer {
					srv.Close()
				}
				err := c.PutBlob(context.Background(), hash, strings.NewReader("hello"), 5)
				if err == nil {
					t.Fatal("PutBlob() error = nil, want an error")
				}

				if strings.Contains(err.Error(), testCredential) || strings.Contains(err.Error(), key) {
					t.Error("error message leaks the credential")
				}
			})
		}
	})
}

func TestGetBlob(t *testing.T) {
	const hash = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824" // SHA-256 of "hello"

	t.Run("downloads a blob", func(t *testing.T) {
		c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/v1/blobs/"+hash {
				t.Errorf("request = %s %s, want GET /v1/blobs/%s", r.Method, r.URL.Path, hash)
			}
			if r.Header.Get("Authorization") != "Member "+testCredential {
				t.Error("unexpected Authorization header")
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Length", "5")
			w.Write([]byte("hello"))
		}))

		body, size, err := c.GetBlob(context.Background(), hash)
		if err != nil {
			t.Fatalf("GetBlob() error = %v, want nil", err)
		}
		defer body.Close()
		if size != 5 {
			t.Errorf("size = %d, want 5", size)
		}
		data, err := io.ReadAll(body)
		if err != nil {
			t.Fatalf("reading body: %v", err)
		}
		if string(data) != "hello" {
			t.Errorf("body = %q, want %q", data, "hello")
		}
	})

	t.Run("response without Content-Length", func(t *testing.T) {
		// Flushing before writing makes the server answer in chunks, with no
		// Content-Length header.
		c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			w.Write([]byte("hello"))
		}))

		body, size, err := c.GetBlob(context.Background(), hash)
		if err == nil {
			body.Close()
			t.Fatal("GetBlob() error = nil, want an error about Content-Length")
		}
		if !strings.Contains(err.Error(), "Content-Length") {
			t.Errorf("error = %v, want it to mention Content-Length", err)
		}

		if !errors.Is(err, ErrNoContentLength) {
			t.Errorf("error = %v, want errors.Is ErrNoContentLength", err)
		}
		
		if body != nil || size != 0 {
			t.Errorf("got body = %v, size = %d, want nil and 0 on error", body, size)
		}
	})

	t.Run("blob not found", func(t *testing.T) {
		c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":"NOT_FOUND","message":"resource not found"}`))
		}))

		_, _, err := c.GetBlob(context.Background(), hash)
		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("GetBlob() error = %v, want *APIError", err)
		}
		if string(apiErr.Code) != "NOT_FOUND" {
			t.Errorf("Code = %q, want NOT_FOUND", apiErr.Code)
		}
	})

	t.Run("canceled before the request", func(t *testing.T) {
		var hits atomic.Int32
		c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
		}))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, _, err := c.GetBlob(ctx, hash)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("GetBlob() error = %v, want context.Canceled", err)
		}
		if hits.Load() != 0 {
			t.Error("a request reached the server even though the context was already canceled")
		}
	})

	t.Run("canceled during the request", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		started := make(chan struct{}, 1)
		c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case started <- struct{}{}:
			default:
			}
			select { // never answers: the client has to give up on its own
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		}))
		go func() {
			select {
			case <-started:
				cancel()
			case <-ctx.Done():
			}
		}()

		_, _, err := c.GetBlob(ctx, hash)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("GetBlob() error = %v, want context.Canceled", err)
		}
	})

	t.Run("errors do not leak the credential", func(t *testing.T) {
		key := strings.Split(testCredential, ":")[1]
		tests := []struct {
			name        string
			handler     http.HandlerFunc
			closeServer bool
		}{
			{"unauthorized", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
				w.Write([]byte(`{"error":"UNAUTHORIZED","message":"unauthorized"}`))
			}, false},
			{"not found", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)
				w.Write([]byte(`{"error":"NOT_FOUND","message":"resource not found"}`))
			}, false},
			{"response outside the protocol", func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "bad gateway", http.StatusBadGateway)
			}, false},
			{"missing Content-Length", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				w.(http.Flusher).Flush()
				w.Write([]byte("hello"))
			}, false},
			{"server unreachable", func(w http.ResponseWriter, r *http.Request) {}, true},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				c, srv := newTestClient(t, tt.handler)
				if tt.closeServer {
					srv.Close()
				}
				body, _, err := c.GetBlob(context.Background(), hash)
				if body != nil {
					body.Close()
				}
				if err == nil {
					t.Fatal("GetBlob() error = nil, want an error")
				}
				if strings.Contains(err.Error(), testCredential) || strings.Contains(err.Error(), key) {
					t.Error("error message leaks the credential")
				}
			})
		}
	})
}
