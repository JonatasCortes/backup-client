// Package httpclient talks to the routes of the backup server and turns the
// error responses into Go types. It knows nothing about folders,
// configuration or screens: it receives values, speaks HTTP and returns
// values or errors.
package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// maxErrorBody is how much of an error response is read to find its code.
const maxErrorBody = 64 << 10

// Client talks to the routes of the backup server.
type Client struct {
	server     string
	credential string
	hc         *http.Client
}

// NewClient returns a Client for the server at the given address (without a
// trailing slash). A nil hc means a default http.Client without a timeout.
func NewClient(server, credential string, hc *http.Client) *Client {
	if hc == nil {
		// No Timeout on purpose: a blob of gigabytes does not fit a fixed
		// time. Cancellation comes from the context.
		hc = &http.Client{}
	}
	return &Client{server: server, credential: credential, hc: hc}
}

// Propose sends the hashes of the files to back up and returns the ones the
// server does not have yet, in the order received.
func (c *Client) Propose(ctx context.Context, hashes []string) ([]string, error) {
	if hashes == nil {
		hashes = []string{} // a nil slice would be encoded as null
	}
	in := struct {
		Hashes []string `json:"hashes"`
	}{Hashes: hashes}
	var out struct {
		Missing []string `json:"missing"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/v1/backup/propose", nil, in, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Missing == nil {
		out.Missing = []string{}
	}
	return out.Missing, nil
}

// CreateSnapshot asks the server to create a snapshot. It is not idempotent.
func (c *Client) CreateSnapshot(ctx context.Context, req CreateSnapshotRequest) (CreatedSnapshot, error) {
	// Copy the files: the dates are converted to UTC and the caller's slice
	// must stay as it was. A nil slice would be encoded as null.
	files := make([]FileEntry, len(req.Files))
	for i, f := range req.Files {
		f.ModTime = f.ModTime.UTC()
		files[i] = f
	}
	req.Files = files

	var out CreatedSnapshot
	if err := c.doJSON(ctx, http.MethodPost, "/v1/snapshots", nil, req, http.StatusCreated, &out); err != nil {
		return CreatedSnapshot{}, err
	}
	return out, nil
}

// ListSnapshots returns the member's snapshots, newest first. An empty folder
// means no filter.
func (c *Client) ListSnapshots(ctx context.Context, folder string) ([]SnapshotSummary, error) {
	var query url.Values
	if folder != "" {
		query = url.Values{"folder": {folder}}
	}
	var out struct {
		Snapshots []SnapshotSummary `json:"snapshots"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/v1/snapshots", query, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Snapshots == nil {
		out.Snapshots = []SnapshotSummary{}
	}
	return out.Snapshots, nil
}

// GetSnapshot returns a snapshot with all of its files.
func (c *Client) GetSnapshot(ctx context.Context, id string) (Snapshot, error) {
	var out Snapshot
	if err := c.doJSON(ctx, http.MethodGet, snapshotPath(id), nil, nil, http.StatusOK, &out); err != nil {
		return Snapshot{}, err
	}
	if out.Files == nil {
		out.Files = []FileEntry{}
	}
	return out, nil
}

// DeleteSnapshot deletes the record of a snapshot.
func (c *Client) DeleteSnapshot(ctx context.Context, id string) error {
	return c.doJSON(ctx, http.MethodDelete, snapshotPath(id), nil, nil, http.StatusNoContent, nil)
}

// snapshotPath returns the route of a snapshot. The id is what the person
// typed, so it goes into the URL escaped.
func snapshotPath(id string) string {
	return "/v1/snapshots/" + url.PathEscape(id)
}

// doJSON runs a request whose body (in) and answer (out) are JSON; either
// may be nil. It returns nil only when the server answered with the status
// want and, if out is not nil, the answer was decoded into it.
func (c *Client) doJSON(ctx context.Context, method, path string, query url.Values, in any, want int, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encoding request: %w", err)
		}
		body = bytes.NewReader(data)
	}
	req, err := c.newRequest(ctx, method, path, query, body)
	if err != nil {
		return fmt.Errorf("building request: %w", err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp, want); err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decoding server response: %w", err)
	}
	return nil
}

// newRequest builds a request for the route path, with the query (if any)
// and the Authorization header already set.
func (c *Client) newRequest(ctx context.Context, method, path string, query url.Values, body io.Reader) (*http.Request, error) {
	target := c.server + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Member "+c.credential)
	return req, nil
}

// do runs the request. A network failure becomes a *ConnectError; a
// cancelled context (Ctrl+C) is not a network failure and returns the error
// of the context.
func (c *Client) do(req *http.Request) (*http.Response, error) {
	resp, err := c.hc.Do(req)
	if err == nil {
		return resp, nil
	}
	if ctxErr := req.Context().Err(); ctxErr != nil {
		return nil, ctxErr
	}
	// The *url.Error repeats the URL, which ConnectError already shows.
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	return nil, &ConnectError{Server: c.server, Err: err}
}

// checkStatus returns nil if the response has the status want. Otherwise it
// returns an *APIError with the code found in the body, or an empty code if
// the body does not follow the protocol. Only the code is read: the
// message is never kept.
func checkStatus(resp *http.Response, want int) error {
	if resp.StatusCode == want {
		return nil
	}
	var body struct {
		Error string `json:"error"`
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	if err == nil && json.Unmarshal(data, &body) != nil {
		body.Error = ""
	}
	return &APIError{Status: resp.StatusCode, Code: body.Error}
}

//PutBlob uploads a single blob stream to the server. The hash must be a 64-char lowercase hex SHA-256 string. size is the exact byte length to be read from r.
//Note: PutBlob does NOT close the io.Reader. Closing the underlying data source is the sole responsibility of the caller.
func (c *Client) PutBlob(ctx context.Context, hash string, r io.Reader, size int64) error {
	
	//faço o caminho url
	path := "/v1/blobs/" + url.PathEscape(hash)

	//usar requisição HTTP
	req, err := c.newRequest(ctx, http.MethodPut, path, nil, r)

	if err != nil {
    	return err
	}

	req.ContentLength = size

	//tipo do conteúdo
	req.Header.Set("Content-Type", "application/octet-stream")

	//envio da requisição
	resp, err := c.do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	
	//resposta
	if err := checkStatus(resp, http.StatusCreated); err != nil {
		return err
	}

	return nil
}

// GetBlob downloads a blob stream from the server. On success (HTTP 200), it returns the response body stream and the expected Content-Length size.
// The caller MUST close the returned body when done reading.
func (c *Client) GetBlob(ctx context.Context, hash string) (body io.ReadCloser, size int64, err error) {

	path := "/v1/blobs/" + url.PathEscape(hash)

	req, err := c.newRequest(ctx, "GET", path, nil, nil)
	if err != nil {
		return nil, 0, err
	}

	resp, err := c.do(req)
	if err != nil {
		return nil, 0, err
	}

	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, 0, checkStatus(resp, http.StatusOK)
	}

	if resp.ContentLength < 0 {
		resp.Body.Close()
		return nil, 0, fmt.Errorf("invalid response from server: missing Content-Length header")
	}

	return resp.Body, resp.ContentLength, nil
}
