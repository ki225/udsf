package sbi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	udsfcontext "github.com/ki225/udsf/internal/context"
)

func TestRecordExpiryOverH2C(t *testing.T) {
	type notification struct {
		protocol int
		method   string
		location string
		record   udsfcontext.Record
		err      error
	}
	received := make(chan notification, 4)
	callback := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		record, err := readRecord(request)
		received <- notification{request.ProtoMajor, request.Method, request.Header.Get("Content-Location"), record, err}
		w.WriteHeader(http.StatusNoContent)
	}))
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	callback.Config.Protocols = protocols
	callback.Start()
	t.Cleanup(callback.Close)

	client, base := startSBIWithExpiry(t, ExpiryPolicy{CallbackOrigins: []string{callback.URL}})
	path := base + "/nudsf-dr/v1/lab/amf/records/expiring"
	ttl := time.Now().Add(time.Second).UTC()
	expiring := udsfcontext.Record{
		Meta:   udsfcontext.RecordMeta{TTL: &ttl, CallbackReference: callback.URL + "/notification"},
		Blocks: []udsfcontext.Block{{ID: "context", ContentType: "application/octet-stream", Value: []byte("expiring")}},
	}
	put := func(path string, record udsfcontext.Record, status int) *http.Response {
		t.Helper()
		body, contentType, err := encodeRecord(record)
		if err != nil {
			t.Fatal(err)
		}
		return request(t, client, http.MethodPut, path, contentType, body, nil, status)
	}
	disallowed := expiring
	disallowed.Meta.CallbackReference = "http://127.0.0.1:1/notification"
	put(path, disallowed, 400)
	checkRecord(t, put(path, expiring, 201), expiring)
	put(path+"-replaced", expiring, 201)
	put(path+"-replaced", udsfcontext.Record{}, 204)
	put(path+"-deleted", expiring, 201)
	request(t, client, http.MethodDelete, path+"-deleted", "", nil, nil, 204)
	past := time.Now().Add(-time.Minute).UTC()
	put(path+"-past", udsfcontext.Record{Meta: udsfcontext.RecordMeta{TTL: &past}}, 201)
	request(t, client, http.MethodGet, path+"-past", "", nil, nil, 404)

	select {
	case event := <-received:
		if event.err != nil || event.protocol != 2 || event.method != http.MethodPost || event.location != path {
			t.Fatalf("unexpected callback: %+v", event)
		}
		if event.record.Meta.TTL == nil || !event.record.Meta.TTL.Equal(ttl) || len(event.record.Blocks) != 1 || string(event.record.Blocks[0].Value) != "expiring" {
			t.Fatalf("unexpected expired Record: %+v", event.record)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("expiry callback did not arrive")
	}
	request(t, client, http.MethodGet, path, "", nil, nil, 404)
	request(t, client, http.MethodGet, path+"-replaced", "", nil, nil, 200)
	select {
	case event := <-received:
		t.Fatalf("unexpected callback: %+v", event)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestRecordTTLPolicy(t *testing.T) {
	const maxTTL = time.Minute
	client, base := startSBIWithExpiry(t, ExpiryPolicy{MaxTTL: maxTTL})
	path := base + "/nudsf-dr/v1/lab/amf/records/limited"
	ttl := time.Now().Add(time.Hour).UTC()
	record := udsfcontext.Record{Meta: udsfcontext.RecordMeta{TTL: &ttl}}
	body, mediaType, err := encodeRecord(record)
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []int{201, 200} {
		before := time.Now().Add(maxTTL)
		response := request(t, client, http.MethodPut, path, mediaType, body, nil, status)
		stored, err := readRecord(&http.Request{Header: response.Header, Body: response.Body})
		if err != nil || stored.Meta.TTL == nil || stored.Meta.TTL.Before(before) || stored.Meta.TTL.After(time.Now().Add(maxTTL)) {
			t.Fatalf("invalid applied ttl: %+v, %v", stored.Meta, err)
		}
	}
	existing := request(t, client, http.MethodGet, path, "", nil, nil, 200)
	rejected := request(t, client, http.MethodPut, path+"?get-previous=true", mediaType, body, nil, 403)
	var problem struct {
		Cause string `json:"cause"`
	}
	if err := json.NewDecoder(rejected.Body).Decode(&problem); err != nil || problem.Cause != "TTL_VALUE_NOT_ALLOWED" {
		t.Fatalf("unexpected error: %+v, %v", problem, err)
	}
	after := request(t, client, http.MethodGet, path, "", nil, nil, 200)
	if existing.Header.Get("ETag") != after.Header.Get("ETag") {
		t.Fatal("rejected request updated the record")
	}
}
