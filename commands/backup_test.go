package commands

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"backup-client/httpclient"
	"backup-client/scan"
)

// ---------------------------------------------------------------------------
// Fakes: nenhum deles toca a rede ou o disco.
// ---------------------------------------------------------------------------

type putCall struct {
	hash string
	size int64
	data string
}

// fakeSnapshotCreator simula a rede e registra o que Backup chama.
type fakeSnapshotCreator struct {
	// configuração
	missing    []string
	proposeErr error
	putErr     error
	createErr  error
	snapshotID string

	// registro
	events         []string // "propose", "put:<hash>", "create"
	proposeCalls   [][]string
	putCalls       []putCall
	createCalls    int
	createdRequest httpclient.CreateSnapshotRequest
}

func (f *fakeSnapshotCreator) Propose(ctx context.Context, hashes []string) ([]string, error) {
	f.events = append(f.events, "propose")
	f.proposeCalls = append(f.proposeCalls, append([]string(nil), hashes...))
	if f.proposeErr != nil {
		return nil, f.proposeErr
	}
	return f.missing, nil
}

// PutBlob lê o corpo inteiro, como o net/http faria. Se o corpo não tem
// exatamente size bytes, falha como o net/http (Content-Length diferente).
func (f *fakeSnapshotCreator) PutBlob(ctx context.Context, hash string, r io.Reader, size int64) error {
	f.events = append(f.events, "put:"+hash)
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	f.putCalls = append(f.putCalls, putCall{hash: hash, size: size, data: string(data)})
	if int64(len(data)) != size {
		return errors.New("http: ContentLength does not match the body")
	}
	return f.putErr
}

func (f *fakeSnapshotCreator) CreateSnapshot(ctx context.Context, req httpclient.CreateSnapshotRequest) (httpclient.CreatedSnapshot, error) {
	f.events = append(f.events, "create")
	f.createCalls++
	f.createdRequest = req
	if f.createErr != nil {
		return httpclient.CreatedSnapshot{}, f.createErr
	}
	return httpclient.CreatedSnapshot{SnapshotID: f.snapshotID}, nil
}

// trackedReader é o leitor devolvido por Open; registra o Close.
type trackedReader struct {
	io.Reader
	closed bool
}

func (t *trackedReader) Close() error {
	t.closed = true
	return nil
}

// fakeDiskFile descreve um arquivo do disco falso.
type fakeDiskFile struct {
	rel     string
	hash    string
	size    int64  // o que HashFile devolve
	content string // o que Open devolve
	mod     time.Time
}

// diskFile cria um arquivo cujo tamanho confere com o conteúdo.
func diskFile(rel, hash, content string) fakeDiskFile {
	return fakeDiskFile{rel: rel, hash: hash, size: int64(len(content)), content: content}
}

func absOf(rel string) string { return "/fake/" + rel }

type hashResult struct {
	hash string
	size int64
	err  error
}

// fakeFileScanner simula o disco para List, HashFile e Open.
type fakeFileScanner struct {
	entries []scan.Entry
	hashes  map[string]hashResult // chave: AbsPath
	content map[string]string     // chave: AbsPath
	openErr map[string]error      // chave: AbsPath

	listErr error
	warning string // escrito em warn por List

	listCalls int
	hashCalls []string
	opened    []*trackedReader
}

func newFakeScanner(files ...fakeDiskFile) *fakeFileScanner {
	s := &fakeFileScanner{
		entries: []scan.Entry{},
		hashes:  map[string]hashResult{},
		content: map[string]string{},
		openErr: map[string]error{},
	}
	for _, f := range files {
		abs := absOf(f.rel)
		s.entries = append(s.entries, scan.Entry{Path: f.rel, AbsPath: abs, ModTime: f.mod})
		s.hashes[abs] = hashResult{hash: f.hash, size: f.size}
		s.content[abs] = f.content
	}
	return s
}

func (f *fakeFileScanner) List(ctx context.Context, root string, warn io.Writer) ([]scan.Entry, error) {
	f.listCalls++
	if f.warning != "" {
		io.WriteString(warn, f.warning)
	}
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.entries, nil
}

func (f *fakeFileScanner) HashFile(ctx context.Context, absPath string) (string, int64, error) {
	f.hashCalls = append(f.hashCalls, absPath)
	r, ok := f.hashes[absPath]
	if !ok {
		return "", 0, errors.New("fake scanner: unexpected file " + absPath)
	}
	return r.hash, r.size, r.err
}

func (f *fakeFileScanner) Open(absPath string) (io.ReadCloser, error) {
	if err := f.openErr[absPath]; err != nil {
		return nil, err
	}
	data, ok := f.content[absPath]
	if !ok {
		return nil, errors.New("fake scanner: unexpected open " + absPath)
	}
	tr := &trackedReader{Reader: strings.NewReader(data)}
	f.opened = append(f.opened, tr)
	return tr, nil
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func runBackup(t *testing.T, args []string, c *fakeSnapshotCreator, s *fakeFileScanner) (stdout, stderr string, err error) {
	t.Helper()
	var out, errBuf bytes.Buffer
	err = Backup(context.Background(), args, &out, &errBuf, c, s)
	return out.String(), errBuf.String(), err
}

func assertContains(t *testing.T, name, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Errorf("%s should contain %q, got:\n%s", name, want, got)
	}
}

func assertNotContains(t *testing.T, name, got, unwanted string) {
	t.Helper()
	if strings.Contains(got, unwanted) {
		t.Errorf("%s should not contain %q, got:\n%s", name, unwanted, got)
	}
}

// defaultArgs usa --name para não depender do caminho.
var defaultArgs = []string{"--path", "/fake", "--name", "docs"}

// ---------------------------------------------------------------------------
// Sucesso
// ---------------------------------------------------------------------------

func TestBackup_NewSnapshot(t *testing.T) {
	// Datas em fuso diferente de UTC: o cliente deve enviá-las em UTC.
	zone := time.FixedZone("BRT", -3*60*60)
	modA := time.Date(2026, 1, 2, 3, 4, 5, 0, zone)
	modB := time.Date(2026, 2, 3, 4, 5, 6, 0, zone)

	a := diskFile("a.txt", "hash-a", "content A")
	a.mod = modA
	b := diskFile("sub/b.txt", "hash-b", "content BB")
	b.mod = modB
	scanner := newFakeScanner(a, b)
	client := &fakeSnapshotCreator{missing: []string{"hash-a", "hash-b"}, snapshotID: "snap_1"}

	stdout, stderr, err := runBackup(t, []string{"--path", "/fake", "--name", "docs", "--label", "my label"}, client, scanner)
	if err != nil {
		t.Fatalf("Backup returned error: %v", err)
	}

	// stdout só tem o resultado; progresso vai para stderr.
	if want := "snapshot snap_1 created\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	assertContains(t, "stderr", stderr, "scanning folder...")
	assertContains(t, "stderr", stderr, "proposing 2 files to the server...")
	assertContains(t, "stderr", stderr, "uploading 2 missing blobs...")
	assertContains(t, "stderr", stderr, "creating snapshot...")

	if want := [][]string{{"hash-a", "hash-b"}}; !reflect.DeepEqual(client.proposeCalls, want) {
		t.Errorf("Propose calls = %v, want %v", client.proposeCalls, want)
	}

	wantPuts := []putCall{
		{hash: "hash-a", size: 9, data: "content A"},
		{hash: "hash-b", size: 10, data: "content BB"},
	}
	if !reflect.DeepEqual(client.putCalls, wantPuts) {
		t.Errorf("PutBlob calls = %+v, want %+v", client.putCalls, wantPuts)
	}

	wantEvents := []string{"propose", "put:hash-a", "put:hash-b", "create"}
	if !reflect.DeepEqual(client.events, wantEvents) {
		t.Errorf("events = %v, want %v", client.events, wantEvents)
	}

	req := client.createdRequest
	if req.FolderName != "docs" {
		t.Errorf("FolderName = %q, want %q", req.FolderName, "docs")
	}
	if req.Label != "my label" {
		t.Errorf("Label = %q, want %q", req.Label, "my label")
	}
	wantFiles := []httpclient.FileEntry{
		{Path: "a.txt", Size: 9, ModTime: modA.UTC(), Hash: "hash-a"},
		{Path: "sub/b.txt", Size: 10, ModTime: modB.UTC(), Hash: "hash-b"},
	}
	if !reflect.DeepEqual(req.Files, wantFiles) {
		t.Errorf("Files = %+v, want %+v", req.Files, wantFiles)
	}
}

func TestBackup_FullDeduplication(t *testing.T) {
	scanner := newFakeScanner(diskFile("a.txt", "hash-a", "A"), diskFile("b.txt", "hash-b", "B"))
	client := &fakeSnapshotCreator{missing: []string{}, snapshotID: "snap_2"}

	stdout, stderr, err := runBackup(t, defaultArgs, client, scanner)
	if err != nil {
		t.Fatalf("Backup returned error: %v", err)
	}

	if len(client.putCalls) != 0 {
		t.Errorf("PutBlob must never be called, got %d calls", len(client.putCalls))
	}
	if len(scanner.opened) != 0 {
		t.Errorf("no file should be opened, got %d", len(scanner.opened))
	}
	if client.createCalls != 1 {
		t.Errorf("CreateSnapshot calls = %d, want 1", client.createCalls)
	}
	assertNotContains(t, "stderr", stderr, "uploading")
	assertContains(t, "stderr", stderr, "creating snapshot...")
	if want := "snapshot snap_2 created\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestBackup_LocalDeduplication(t *testing.T) {
	scanner := newFakeScanner(
		diskFile("a.txt", "hash-same", "same"),
		diskFile("copy-of-a.txt", "hash-same", "same"),
		diskFile("c.txt", "hash-c", "other"),
	)
	client := &fakeSnapshotCreator{missing: []string{"hash-same"}, snapshotID: "snap_3"}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if err != nil {
		t.Fatalf("Backup returned error: %v", err)
	}

	// Propose recebe só hashes únicos (2), mesmo com 3 arquivos.
	if want := [][]string{{"hash-same", "hash-c"}}; !reflect.DeepEqual(client.proposeCalls, want) {
		t.Errorf("Propose calls = %v, want %v", client.proposeCalls, want)
	}
	// Só 1 upload, lido do primeiro arquivo com esse hash.
	if len(client.putCalls) != 1 || client.putCalls[0].hash != "hash-same" {
		t.Errorf("PutBlob calls = %+v, want exactly one for hash-same", client.putCalls)
	}
	// O retrato continua listando os 3 arquivos.
	if n := len(client.createdRequest.Files); n != 3 {
		t.Errorf("snapshot has %d files, want 3", n)
	}
}

// ---------------------------------------------------------------------------
// Nome da pasta do retrato
// ---------------------------------------------------------------------------

func TestBackup_FolderNameDerivedFromPath(t *testing.T) {
	scanner := newFakeScanner(diskFile("a.txt", "hash-a", "A"))
	client := &fakeSnapshotCreator{missing: []string{}, snapshotID: "snap_4"}

	_, _, err := runBackup(t, []string{"--path", filepath.Join("fake", "Fotos")}, client, scanner)
	if err != nil {
		t.Fatalf("Backup returned error: %v", err)
	}
	if got := client.createdRequest.FolderName; got != "Fotos" {
		t.Errorf("FolderName = %q, want %q", got, "Fotos")
	}
}

func TestBackup_ExplicitNameWins(t *testing.T) {
	scanner := newFakeScanner(diskFile("a.txt", "hash-a", "A"))
	client := &fakeSnapshotCreator{missing: []string{}, snapshotID: "snap_5"}

	_, _, err := runBackup(t, []string{"--path", "/fake/Fotos", "--name", "Fotos2"}, client, scanner)
	if err != nil {
		t.Fatalf("Backup returned error: %v", err)
	}
	if got := client.createdRequest.FolderName; got != "Fotos2" {
		t.Errorf("FolderName = %q, want %q", got, "Fotos2")
	}
}

func TestFolderName(t *testing.T) {
	root := string(filepath.Separator)

	t.Run("root cannot be derived", func(t *testing.T) {
		_, err := folderName(root, "")
		if err == nil {
			t.Fatal("expected error")
		}
		if want := "cannot derive a folder name from " + root + ": use --name"; err.Error() != want {
			t.Errorf("error = %q, want %q", err.Error(), want)
		}
	})

	t.Run("name is not checked", func(t *testing.T) {
		got, err := folderName(root, "anything goes")
		if err != nil || got != "anything goes" {
			t.Errorf("folderName = %q, %v; want %q, nil", got, err, "anything goes")
		}
	})

	t.Run("trailing separator is ignored", func(t *testing.T) {
		got, err := folderName(filepath.Join(root, "home", "Fotos")+root, "")
		if err != nil || got != "Fotos" {
			t.Errorf("folderName = %q, %v; want %q, nil", got, err, "Fotos")
		}
	})
}

// ---------------------------------------------------------------------------
// Validação dos caminhos
// ---------------------------------------------------------------------------

func TestCheckProtocolPath(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string // trecho do motivo; "" = aceito
	}{
		{"simple", "a.txt", ""},
		{"nested", "sub/dir/a.txt", ""},
		{"accents", "relatório final.txt", ""},
		{"exactly 4096 characters", strings.Repeat("a", 4096), ""},
		{"4096 multibyte characters", strings.Repeat("é", 4096), ""},
		{"empty", "", "is empty"},
		{"backslash", `sub\a.txt`, "contains a backslash"},
		{"newline", "a\nb.txt", "contains a control character"},
		{"nul", "a\x00b.txt", "contains a control character"},
		{"tab", "a\tb.txt", "contains a control character"},
		{"4097 characters", strings.Repeat("a", 4097), "is longer than 4096 characters"},
		{"invalid utf-8", "a\xffb.txt", "is not valid UTF-8"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := checkProtocolPath(tc.path)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("checkProtocolPath = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("checkProtocolPath = nil, want error containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want it to contain %q", err.Error(), tc.want)
			}
		})
	}
}

func TestBackup_InvalidPathInTheMiddle(t *testing.T) {
	scanner := newFakeScanner(
		diskFile("ok-1.txt", "hash-1", "1"),
		diskFile(`bad\name.txt`, "hash-2", "2"),
		diskFile("ok-3.txt", "hash-3", "3"),
	)
	client := &fakeSnapshotCreator{}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if err == nil {
		t.Fatal("expected error")
	}
	assertContains(t, "error", err.Error(), `bad\name.txt`)
	assertContains(t, "error", err.Error(), "contains a backslash")
	if len(scanner.hashCalls) != 0 {
		t.Errorf("HashFile must never be called, got %v", scanner.hashCalls)
	}
	if len(client.events) != 0 {
		t.Errorf("no network call expected, got %v", client.events)
	}
}

// ---------------------------------------------------------------------------
// Erros de entrada e de scan
// ---------------------------------------------------------------------------

func TestBackup_MissingPath(t *testing.T) {
	scanner := newFakeScanner()
	client := &fakeSnapshotCreator{}

	_, _, err := runBackup(t, []string{}, client, scanner)
	if err == nil {
		t.Fatal("expected error when --path is missing")
	}
	if want := "missing required option --path"; err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if scanner.listCalls != 0 || len(client.events) != 0 {
		t.Error("nothing should run when a required option is missing")
	}
}

func TestBackup_EmptyFolder(t *testing.T) {
	scanner := newFakeScanner()
	client := &fakeSnapshotCreator{}

	_, _, err := runBackup(t, []string{"--path", "/fake/empty", "--name", "empty"}, client, scanner)
	if err == nil {
		t.Fatal("expected error for empty folder")
	}
	if want := "folder /fake/empty has no regular files"; err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if len(client.events) != 0 || len(scanner.hashCalls) != 0 {
		t.Error("neither hashing nor network should happen")
	}
}

func TestBackup_ScannerListError(t *testing.T) {
	listErr := errors.New("reading folder: boom")
	scanner := newFakeScanner()
	scanner.listErr = listErr
	client := &fakeSnapshotCreator{}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if !errors.Is(err, listErr) {
		t.Fatalf("error = %v, want %v", err, listErr)
	}
	if len(client.events) != 0 {
		t.Errorf("no network call expected, got %v", client.events)
	}
}

func TestBackup_ScannerHashError(t *testing.T) {
	hashErr := errors.New("hashing file: permission denied")
	scanner := newFakeScanner(diskFile("a.txt", "hash-a", "A"))
	scanner.hashes[absOf("a.txt")] = hashResult{err: hashErr}
	client := &fakeSnapshotCreator{}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if !errors.Is(err, hashErr) {
		t.Fatalf("error = %v, want %v", err, hashErr)
	}
	if len(client.proposeCalls) != 0 {
		t.Error("Propose must not be called when hashing fails")
	}
}

func TestBackup_ScanWarningsGoToStderr(t *testing.T) {
	scanner := newFakeScanner(diskFile("a.txt", "hash-a", "A"))
	scanner.warning = "warning: skipping link (not a regular file)\n"
	client := &fakeSnapshotCreator{missing: []string{}, snapshotID: "snap_6"}

	stdout, stderr, err := runBackup(t, defaultArgs, client, scanner)
	if err != nil {
		t.Fatalf("Backup returned error: %v", err)
	}
	assertContains(t, "stderr", stderr, "warning: skipping link")
	assertNotContains(t, "stdout", stdout, "warning")
}

// ---------------------------------------------------------------------------
// Erros de rede/API
// ---------------------------------------------------------------------------

func TestBackup_ProposeError(t *testing.T) {
	apiErr := &httpclient.APIError{Status: 500, Code: "INTERNAL_ERROR"}
	scanner := newFakeScanner(diskFile("a.txt", "hash-a", "A"))
	client := &fakeSnapshotCreator{proposeErr: apiErr}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if err == nil {
		t.Fatal("expected error")
	}
	if want := FormatAPIError(apiErr).Error(); err.Error() != want {
		t.Errorf("error = %q, want %q (via FormatAPIError)", err.Error(), want)
	}
	if len(client.putCalls) != 0 || client.createCalls != 0 {
		t.Error("PutBlob/CreateSnapshot must not run after a Propose failure")
	}
}

func TestBackup_PutBlobInternalError(t *testing.T) {
	apiErr := &httpclient.APIError{Status: 500, Code: "INTERNAL_ERROR"}
	scanner := newFakeScanner(diskFile("a.txt", "hash-a", "A"), diskFile("b.txt", "hash-b", "B"))
	client := &fakeSnapshotCreator{missing: []string{"hash-a", "hash-b"}, putErr: apiErr}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if err == nil {
		t.Fatal("expected error")
	}
	if want := FormatAPIError(apiErr).Error(); err.Error() != want {
		t.Errorf("error = %q, want %q (via FormatAPIError)", err.Error(), want)
	}
	if len(client.putCalls) != 1 {
		t.Errorf("PutBlob calls = %d, want 1 (stop at first failure)", len(client.putCalls))
	}
	if client.createCalls != 0 {
		t.Error("CreateSnapshot must not run after an upload failure")
	}
}

func TestBackup_PutBlobInvalidHash(t *testing.T) {
	scanner := newFakeScanner(diskFile("sub/a.txt", "hash-a", "A"))
	client := &fakeSnapshotCreator{
		missing: []string{"hash-a"},
		putErr:  &httpclient.APIError{Status: 400, Code: "INVALID_HASH"},
	}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if err == nil {
		t.Fatal("expected error")
	}
	want := "the file sub/a.txt changed while it was being backed up: run the backup again"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if client.createCalls != 0 {
		t.Error("CreateSnapshot must not run after INVALID_HASH")
	}
}

func TestBackup_FileShrankBeforeUpload(t *testing.T) {
	// O hash disse 10 bytes, mas o arquivo agora só tem 4.
	f := diskFile("a.txt", "hash-a", "tiny")
	f.size = 10
	scanner := newFakeScanner(f)
	client := &fakeSnapshotCreator{missing: []string{"hash-a"}}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if err == nil {
		t.Fatal("expected error")
	}
	want := "the file a.txt changed while it was being backed up: run the backup again"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	assertNotContains(t, "error", err.Error(), "cannot reach the server")
	if client.createCalls != 0 {
		t.Error("CreateSnapshot must not run")
	}
}

func TestBackup_FileGrewBeforeUpload(t *testing.T) {
	// O hash disse 4 bytes, mas o arquivo agora tem 12: só 4 podem ser enviados.
	f := diskFile("a.txt", "hash-a", "grew a lot!!")
	f.size = 4
	scanner := newFakeScanner(f)
	client := &fakeSnapshotCreator{missing: []string{"hash-a"}, snapshotID: "snap_7"}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if err != nil {
		t.Fatalf("Backup returned error: %v", err)
	}
	if len(client.putCalls) != 1 {
		t.Fatalf("PutBlob calls = %d, want 1", len(client.putCalls))
	}
	if got := client.putCalls[0]; got.size != 4 || got.data != "grew" {
		t.Errorf("PutBlob got size=%d data=%q, want size=4 data=%q", got.size, got.data, "grew")
	}
}

func TestBackup_NetworkFailureWithIntactFile(t *testing.T) {
	connErr := &httpclient.ConnectError{Server: "http://backup.test", Err: errors.New("connection refused")}
	scanner := newFakeScanner(diskFile("a.txt", "hash-a", "A"))
	client := &fakeSnapshotCreator{missing: []string{"hash-a"}, putErr: connErr}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if err == nil {
		t.Fatal("expected error")
	}
	if want := FormatAPIError(connErr).Error(); err.Error() != want {
		t.Errorf("error = %q, want %q (via FormatAPIError)", err.Error(), want)
	}
	assertNotContains(t, "error", err.Error(), "changed while")
}

func TestBackup_CreateSnapshotErrors(t *testing.T) {
	tests := []struct {
		name string
		code string
		want string
	}{
		{
			"missing blobs", "MISSING_BLOBS",
			"the server is missing files that were just uploaded: run the backup again",
		},
		{
			"invalid request", "INVALID_REQUEST",
			"the server refused the snapshot: check --name, --label and the file names",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			scanner := newFakeScanner(diskFile("a.txt", "hash-a", "A"))
			client := &fakeSnapshotCreator{
				missing:   []string{},
				createErr: &httpclient.APIError{Status: 400, Code: tc.code},
			}

			stdout, _, err := runBackup(t, defaultArgs, client, scanner)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			assertNotContains(t, "stdout", stdout, "created")
		})
	}
}

func TestBackup_CreateSnapshotOtherErrorUsesFormatAPIError(t *testing.T) {
	apiErr := &httpclient.APIError{Status: 500, Code: "INTERNAL_ERROR"}
	scanner := newFakeScanner(diskFile("a.txt", "hash-a", "A"))
	client := &fakeSnapshotCreator{missing: []string{}, createErr: apiErr}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if err == nil {
		t.Fatal("expected error")
	}
	if want := FormatAPIError(apiErr).Error(); err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

// ---------------------------------------------------------------------------
// Ctrl+C
// ---------------------------------------------------------------------------

func TestBackup_CancelledDuringPropose(t *testing.T) {
	scanner := newFakeScanner(diskFile("a.txt", "hash-a", "A"))
	client := &fakeSnapshotCreator{proposeErr: context.Canceled}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if err != context.Canceled {
		t.Fatalf("error = %v, want context.Canceled untouched", err)
	}
	if client.createCalls != 0 {
		t.Error("CreateSnapshot must not run")
	}
}

func TestBackup_CancelledDuringPutBlob(t *testing.T) {
	scanner := newFakeScanner(diskFile("a.txt", "hash-a", "A"))
	client := &fakeSnapshotCreator{missing: []string{"hash-a"}, putErr: context.Canceled}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if err != context.Canceled {
		t.Fatalf("error = %v, want context.Canceled untouched", err)
	}
	if client.createCalls != 0 {
		t.Error("CreateSnapshot must not run")
	}
}

// ---------------------------------------------------------------------------
// Arquivos abertos
// ---------------------------------------------------------------------------

func TestBackup_ClosesEveryFile(t *testing.T) {
	scanner := newFakeScanner(
		diskFile("a.txt", "hash-a", "A"),
		diskFile("b.txt", "hash-b", "BB"),
		diskFile("c.txt", "hash-c", "CCC"),
	)
	client := &fakeSnapshotCreator{missing: []string{"hash-a", "hash-b", "hash-c"}, snapshotID: "snap_8"}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if err != nil {
		t.Fatalf("Backup returned error: %v", err)
	}
	if len(scanner.opened) != 3 {
		t.Fatalf("opened %d files, want 3", len(scanner.opened))
	}
	for i, r := range scanner.opened {
		if !r.closed {
			t.Errorf("file %d was not closed", i)
		}
	}
}

func TestBackup_ClosesFileWhenUploadFails(t *testing.T) {
	scanner := newFakeScanner(diskFile("a.txt", "hash-a", "A"))
	client := &fakeSnapshotCreator{
		missing: []string{"hash-a"},
		putErr:  &httpclient.APIError{Status: 500, Code: "INTERNAL_ERROR"},
	}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if err == nil {
		t.Fatal("expected error")
	}
	if len(scanner.opened) != 1 || !scanner.opened[0].closed {
		t.Error("the file must be closed even when the upload fails")
	}
}

func TestBackup_OpenError(t *testing.T) {
	openErr := errors.New("permission denied")
	scanner := newFakeScanner(
		diskFile("a.txt", "hash-a", "A"),
		diskFile("b.txt", "hash-b", "B"),
		diskFile("c.txt", "hash-c", "C"),
	)
	scanner.openErr[absOf("b.txt")] = openErr
	client := &fakeSnapshotCreator{missing: []string{"hash-a", "hash-b", "hash-c"}}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if !errors.Is(err, openErr) {
		t.Fatalf("error = %v, want it to wrap %v", err, openErr)
	}
	assertContains(t, "error", err.Error(), "cannot read b.txt")
	if len(client.putCalls) != 1 {
		t.Errorf("PutBlob calls = %d, want 1 (stop right after the failure)", len(client.putCalls))
	}
	if client.createCalls != 0 {
		t.Error("CreateSnapshot must not run")
	}
}

func TestBackup_UnknownHashFromServer(t *testing.T) {
	scanner := newFakeScanner(diskFile("a.txt", "hash-a", "A"))
	client := &fakeSnapshotCreator{missing: []string{"hash-zzz"}}

	_, _, err := runBackup(t, defaultArgs, client, scanner)
	if err == nil {
		t.Fatal("expected error")
	}
	if want := "the server asked for an unknown file: hash-zzz"; err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if len(client.putCalls) != 0 || client.createCalls != 0 {
		t.Error("nothing should be uploaded or created")
	}
}
