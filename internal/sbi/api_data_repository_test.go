package sbi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	udsfcontext "github.com/ki225/udsf/internal/context"
	"github.com/ki225/udsf/internal/sbi/processor"
)

func TestRecordOverH2C(t *testing.T) {
	client, base := startSBI(t)
	path := base + "/nudsf-dr/v1/lab/amf-a/records/ue%2F001+lab"
	other := base + "/nudsf-dr/v1/lab/amf-b/records/ue%2F001+lab"
	otherRealm := base + "/nudsf-dr/v1/other/amf-a/records/ue%2F001+lab"
	data := []byte{0, 0xff, '\r', '\n', 1}
	sample := udsfcontext.Record{
		Meta:   udsfcontext.RecordMeta{Tags: map[string][]string{"source": {"amf"}}},
		Blocks: []udsfcontext.Block{{ID: "context", ContentType: "application/octet-stream", Value: data}},
	}
	body, contentType, err := encodeRecord(sample)
	if err != nil {
		t.Fatal(err)
	}
	empty, emptyType, err := encodeRecord(udsfcontext.Record{})
	if err != nil {
		t.Fatal(err)
	}

	created := request(t, client, http.MethodPut, path, contentType, body, nil, 201)
	if got := created.Header.Get("Location"); got != path {
		t.Fatalf("Location = %q, want %q", got, path)
	}
	checkRecord(t, created, sample)
	checkRecord(t, request(t, client, http.MethodGet, path, "", nil, nil, 200), sample)
	for _, isolatedPath := range []string{other, otherRealm} {
		checkRecord(t, request(t, client, http.MethodPut, isolatedPath, contentType, body, nil, 201), sample)
	}

	request(t, client, http.MethodPut, path, contentType, body[:len(body)-12], nil, 400)
	request(t, client, http.MethodPut, path, "application/json", body, nil, 415)
	request(t, client, http.MethodPut, path, emptyType, empty, http.Header{"If-Match": {"\"stale\""}}, 412)
	request(t, client, http.MethodDelete, path+"?get-previous=invalid", "", nil, nil, 400)
	request(t, client, http.MethodPut, path, emptyType,
		bytes.Replace(empty, []byte("{}"), []byte(`{"ttl":"invalid"}`), 1), nil, 400)
	request(t, client, http.MethodPut, path, contentType, bytes.Repeat([]byte("x"), maxRecordBody+1), nil, 413)
	checkRecord(t, request(t, client, http.MethodGet, path, "", nil, nil, 200), sample)

	request(t, client, http.MethodPut, path, emptyType, empty, nil, 204)
	checkRecord(t, request(t, client, http.MethodGet, path, "", nil, nil, 200), udsfcontext.Record{})
	request(t, client, http.MethodDelete, path, "", nil, nil, 204)
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		response := request(t, client, method, path, "", nil, nil, 404)
		var problem struct {
			Cause string `json:"cause"`
		}
		if err := json.NewDecoder(response.Body).Decode(&problem); err != nil || problem.Cause != "RECORD_NOT_FOUND" {
			t.Fatalf("unexpected problem: %+v, %v", problem, err)
		}
	}
	for _, isolatedPath := range []string{other, otherRealm} {
		checkRecord(t, request(t, client, http.MethodGet, isolatedPath, "", nil, nil, 200), sample)
	}
}

func TestSupportedFeaturesOverH2C(t *testing.T) {
	client, base := startSBI(t)
	path := base + "/nudsf-dr/v1/lab/amf/records/features"
	record := udsfcontext.Record{}
	body, mediaType, err := encodeRecord(record)
	if err != nil {
		t.Fatal(err)
	}
	checkRecord(t, request(t, client, http.MethodPut, path+"?supported-features=Af", mediaType, body, nil, 201), record)
	checkRecord(t, request(t, client, http.MethodGet, path+"?supported-features=0", "", nil, nil, 200), record)
	for _, query := range []string{"supported-features=", "supported-features=0x1", "supported-features=1&supported-features=2"} {
		request(t, client, http.MethodDelete, path+"?"+query, "", nil, nil, 400)
	}
	checkRecord(t, request(t, client, http.MethodDelete, path+"?supported-features=a&get-previous=true", "", nil, nil, 200), record)
}

func TestGetPreviousOverH2C(t *testing.T) {
	client, base := startSBI(t)
	path := base + "/nudsf-dr/v1/lab/amf/records/previous"
	withPrevious := path + "?get-previous=true"
	old := udsfcontext.Record{
		Blocks: []udsfcontext.Block{{ID: "context", ContentType: "application/octet-stream", Value: []byte("old")}},
	}
	body, mediaType, err := encodeRecord(old)
	if err != nil {
		t.Fatal(err)
	}
	replacement := udsfcontext.Record{}
	next, nextType, err := encodeRecord(replacement)
	if err != nil {
		t.Fatal(err)
	}
	checkRecord(t, request(t, client, http.MethodPut, withPrevious, mediaType, body, nil, 201), old)
	checkRecord(t, request(t, client, http.MethodPut, withPrevious, nextType, next, nil, 200), old)
	checkRecord(t, request(t, client, http.MethodGet, path, "", nil, nil, 200), replacement)
	request(t, client, http.MethodPut, path+"?get-previous=false", mediaType, body, nil, 204)
	request(t, client, http.MethodGet, withPrevious, "", nil, nil, 400)
	request(t, client, http.MethodDelete, withPrevious+"&get-previous=false", "", nil, nil, 400)
	checkRecord(t, request(t, client, http.MethodDelete, withPrevious, "", nil, nil, 200), old)
	request(t, client, http.MethodDelete, withPrevious, "", nil, nil, 404)
}

func TestConditionalRecordOverH2C(t *testing.T) {
	client, base := startSBI(t)
	path := base + "/nudsf-dr/v1/lab/amf/records/conditions"
	record := udsfcontext.Record{}
	body, mediaType, err := encodeRecord(record)
	if err != nil {
		t.Fatal(err)
	}
	request(t, client, http.MethodPut, path, mediaType, body, http.Header{"If-None-Match": {"*"}}, 201)
	original := request(t, client, http.MethodGet, path, "", nil, nil, 200)
	tag := original.Header.Get("ETag")
	modifiedAt := original.Header.Get("Last-Modified")
	if tag == "" || modifiedAt == "" {
		t.Fatal("missing record validators")
	}
	const getPrevious = "?get-previous=true"
	conflict := request(t, client, http.MethodPut, path+getPrevious, mediaType, body, http.Header{"If-None-Match": {"*"}}, 412)
	checkRecord(t, conflict, record)
	request(t, client, http.MethodGet, path, "", nil, http.Header{"If-None-Match": {"W/" + tag}}, 304)
	request(t, client, http.MethodGet, path, "", nil, http.Header{"If-Modified-Since": {modifiedAt}}, 304)
	current := request(t, client, http.MethodGet, path, "", nil, http.Header{"If-None-Match": {"\"different\""}, "If-Modified-Since": {modifiedAt}}, 200)
	if current.Header.Get("ETag") != tag || current.Header.Get("Content-Type") != original.Header.Get("Content-Type") {
		t.Fatal("failed write changed record validators or representation")
	}
	request(t, client, http.MethodDelete, path, "", nil, http.Header{"If-Match": {"W/" + tag}}, 412)
	request(t, client, http.MethodPut, path, mediaType, body, http.Header{"If-Match": {tag}}, 204)
	request(t, client, http.MethodDelete, path, "", nil, http.Header{"If-Match": {tag}}, 412)
	request(t, client, http.MethodDelete, path, "", nil, http.Header{"If-Match": {"*"}}, 204)
}

func startSBI(t *testing.T) (*http.Client, string) {
	t.Helper()
	return startSBIWithExpiry(t, ExpiryPolicy{})
}

func startSBIWithExpiry(t *testing.T, policy ExpiryPolicy) (*http.Client, string) {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	log := slog.New(slog.DiscardHandler)
	store := udsfcontext.NewExpiringStore(NewExpiryNotifier(log))
	server := NewServer(listener.Addr().String(), processor.New(store), log, policy)
	finished := make(chan error, 1)
	go func() { finished <- server.serve(ctx, listener) }()
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	transport := &http.Transport{Protocols: protocols}
	t.Cleanup(func() {
		transport.CloseIdleConnections()
		stop()
		defer store.Close()
		if err := <-finished; err != nil {
			t.Errorf("server shutdown: %v", err)
		}
	})
	return &http.Client{Transport: transport, Timeout: 5 * time.Second}, "http://" + listener.Addr().String()
}

func TestConcurrentPutOverH2C(t *testing.T) {
	t.Run("unconditional", func(t *testing.T) { testConcurrentPut(t, false, 204) })
	t.Run("create only", func(t *testing.T) { testConcurrentPut(t, true, 412) })
}

func testConcurrentPut(t *testing.T, createOnly bool, secondStatus int) {
	t.Helper()
	client, base := startSBI(t)
	path := base + "/nudsf-dr/v1/lab/amf/records/concurrent"
	type result struct {
		status int
		err    error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for _, value := range []string{"first", "second"} {
		body, contentType, err := encodeRecord(udsfcontext.Record{
			Blocks: []udsfcontext.Block{{ID: "context", ContentType: "application/octet-stream", Value: []byte(value)}},
		})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPut, path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", contentType)
		if createOnly {
			req.Header.Set("If-None-Match", "*")
		}
		go func() {
			<-start
			response, err := client.Do(req)
			if err != nil {
				results <- result{err: err}
				return
			}
			io.Copy(io.Discard, response.Body)
			response.Body.Close()
			results <- result{status: response.StatusCode}
		}()
	}
	close(start)
	counts := make(map[int]int)
	for range 2 {
		got := <-results
		if got.err != nil {
			t.Fatal(got.err)
		}
		counts[got.status]++
	}
	if counts[http.StatusCreated] != 1 || counts[secondStatus] != 1 {
		t.Fatalf("concurrent PUT statuses: %v", counts)
	}
	response := request(t, client, http.MethodGet, path, "", nil, nil, 200)
	record, err := readRecord(&http.Request{Header: response.Header, Body: response.Body})
	if err != nil || len(record.Blocks) != 1 {
		t.Fatalf("unexpected final record: %+v, %v", record, err)
	}
	if value := string(record.Blocks[0].Value); value != "first" && value != "second" {
		t.Fatalf("unexpected final block: %q", value)
	}
}

func request(t *testing.T, client *http.Client, method, path, contentType string, body []byte, headers http.Header, want int) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if headers != nil {
		req.Header = headers.Clone()
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { response.Body.Close() })
	if response.ProtoMajor != 2 || response.StatusCode != want {
		details, _ := io.ReadAll(response.Body)
		t.Fatalf("%s %s returned %s %d, want HTTP/2 %d: %s", method, path, response.Proto, response.StatusCode, want, details)
	}
	if want >= 400 && want != 412 && response.Header.Get("Content-Type") != "application/problem+json" {
		t.Fatalf("unexpected error Content-Type: %s", response.Header.Get("Content-Type"))
	}
	return response
}

func checkRecord(t *testing.T, response *http.Response, want udsfcontext.Record) {
	t.Helper()
	got, err := readRecord(&http.Request{Header: response.Header, Body: response.Body})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(mustJSON(t, got.Meta), mustJSON(t, want.Meta)) || len(got.Blocks) != len(want.Blocks) {
		t.Fatalf("unexpected record: %+v", got)
	}
	for i, block := range got.Blocks {
		expected := want.Blocks[i]
		if block.ID != expected.ID || block.ContentType != expected.ContentType || !bytes.Equal(block.Value, expected.Value) {
			t.Fatalf("block %d = %+v, want %+v", i, block, expected)
		}
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
