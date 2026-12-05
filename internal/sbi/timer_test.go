package sbi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ki225/udsf/internal/context"
)

func TestTimerCRUDAndSearchOverH2C(t *testing.T) {
	client, base := startSBI(t)
	collection := base + timerBasePath + "/realm/storage/timers"
	timerURI := collection + "/timer%2F1+a"
	expires := time.Now().Add(time.Minute).UTC().Truncate(time.Second)
	original := context.Timer{Expires: expires, MetaTags: map[string][]string{"job": {"one", "two"}}}
	updated := original
	updated.Expires = expires.Add(time.Minute)

	created := request(t, client, http.MethodPut, timerURI+"?supported-features=0", "application/json", mustJSON(t, original), nil, 201)
	if created.Header.Get("Location") != timerURI {
		t.Fatalf("unexpected Location %q", created.Header.Get("Location"))
	}
	assertEmptyTimerBody(t, created)
	checkTimer(t, request(t, client, http.MethodGet, timerURI, "", nil, nil, 200), original)
	assertEmptyTimerBody(t, request(t, client, http.MethodPut, timerURI, "application/json", mustJSON(t, updated), nil, 204))
	checkTimer(t, request(t, client, http.MethodGet, timerURI, "", nil, nil, 200), updated)
	request(t, client, http.MethodPut, timerURI, "application/json", []byte(`{"timerId":"payload-id","expires":"2030-01-01T00:00:00Z"}`), nil, 400)
	request(t, client, http.MethodGet, timerURI, "", nil, http.Header{"Accept": {"application/json;q=0, */*;q=1"}}, 406)
	request(t, client, http.MethodPost, timerURI, "", nil, nil, 501)
	notAllowed := request(t, client, http.MethodPatch, collection, "", nil, nil, 405)
	if allow := notAllowed.Header.Get("Allow"); !strings.Contains(allow, "GET") || !strings.Contains(allow, "DELETE") {
		t.Fatalf("invalid Allow header: %q", allow)
	}

	assertEmptyTimerBody(t, request(t, client, http.MethodPatch, timerURI, "application/json-patch+json",
		[]byte(`[{"op":"add","path":"/metaTags/job/-","value":"three"},{"op":"copy","from":"/metaTags/job","path":"/metaTags/copied"}]`), nil, 204))
	patched := request(t, client, http.MethodPatch, timerURI, "application/json-patch+json",
		[]byte(`[{"op":"remove","path":"/expires"},{"op":"add","path":"/metaTags/phase","value":["done"]}]`), nil, 200)
	var report struct {
		Report []timerPatchFailure `json:"report"`
	}
	if err := json.NewDecoder(patched.Body).Decode(&report); err != nil || len(report.Report) != 1 || report.Report[0].Path != "/expires" {
		t.Fatalf("unexpected report %+v (%v)", report, err)
	}
	updated.MetaTags = map[string][]string{"job": {"one", "two", "three"}, "copied": {"one", "two", "three"}, "phase": {"done"}}
	checkTimer(t, request(t, client, http.MethodGet, timerURI, "", nil, nil, 200), updated)

	filter := "?filter=" + url.QueryEscape(`{"op":"EQ","tag":"job","value":"three"}`)
	checkTimerIDs(t, request(t, client, http.MethodGet, collection+filter, "", nil, nil, 200), "timer/1+a")
	request(t, client, http.MethodGet, collection+filter+"&expired-filter", "", nil, nil, 204)
	request(t, client, http.MethodGet, collection, "", nil, nil, 400)
	request(t, client, http.MethodGet, collection+"?filter="+url.QueryEscape(`{"op":"NE","tag":"job","value":"three"}`), "", nil, nil, 400)
	request(t, client, http.MethodPut, collection+"/other", "application/json", mustJSON(t, original), nil, 201)
	checkTimerIDs(t, request(t, client, http.MethodDelete, collection+filter, "", nil, nil, 200), "timer/1+a")
	missing := request(t, client, http.MethodGet, timerURI, "", nil, nil, 404)
	var details struct {
		Cause string `json:"cause"`
	}
	if err := json.NewDecoder(missing.Body).Decode(&details); err != nil || details.Cause != "TIMER_NOT_FOUND" {
		t.Fatalf("unexpected ProblemDetails: %+v (%v)", details, err)
	}
	request(t, client, http.MethodDelete, collection+"/other", "", nil, nil, 204)
	request(t, client, http.MethodDelete, collection+filter, "", nil, nil, 204)
	request(t, client, http.MethodGet, base+timerBasePath+"/realm/other/timers?expired-filter", "", nil, nil, 404)
}

func TestTimerExpiryOverH2C(t *testing.T) {
	type notice struct {
		id, callback, method, media string
		protocol                    int
		timer                       context.Timer
		err                         error
	}
	notices := make(chan notice, 8)
	callback := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var fields map[string]json.RawMessage
		err := json.NewDecoder(r.Body).Decode(&fields)
		payload, _ := json.Marshal(fields)
		var timer context.Timer
		if err == nil {
			err = json.Unmarshal(payload, &timer)
		}
		notices <- notice{id: timer.TimerID, callback: string(fields["callbackReference"]), method: r.Method, media: r.Header.Get("Content-Type"), protocol: r.ProtoMajor, timer: timer, err: err}
		w.WriteHeader(http.StatusNoContent)
	}))
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	callback.Config.Protocols = protocols
	callback.Start()
	t.Cleanup(callback.Close)
	client, base := startSBIWithPolicies(t, ExpiryPolicy{}, []string{callback.URL})
	collection := base + timerBasePath + "/realm/storage/timers"
	expires := time.Now().Add(time.Second).UTC()
	retain := uint32(30)
	timer := context.Timer{Expires: expires, MetaTags: map[string][]string{"set": {"retained"}}, CallbackReference: callback.URL + "/timer", DeleteAfter: &retain}
	create := func(id string, value context.Timer) {
		t.Helper()
		request(t, client, http.MethodPut, collection+"/"+id, "application/json", mustJSON(t, value), nil, 201)
	}
	create("retained", timer)
	create("other", context.Timer{Expires: expires, DeleteAfter: &retain})
	create("cancelled", timer)
	request(t, client, http.MethodDelete, collection+"/cancelled", "", nil, nil, 204)
	create("rescheduled", timer)
	replacement := context.Timer{Expires: expires.Add(time.Minute)}
	request(t, client, http.MethodPut, collection+"/rescheduled", "application/json", mustJSON(t, replacement), nil, 204)
	select {
	case event := <-notices:
		if event.err != nil || event.id != "retained" || event.callback != "" || event.method != http.MethodPost || event.media != "application/json" || event.protocol != 2 || !event.timer.Expires.Equal(expires) {
			t.Fatalf("unexpected expiry notification: %+v", event)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timer notification did not arrive")
	}
	checkTimer(t, request(t, client, http.MethodGet, collection+"/retained", "", nil, nil, 200), timer)
	filter := "?expired-filter&filter=" + url.QueryEscape(`{"op":"EQ","tag":"set","value":"retained"}`)
	checkTimerIDs(t, request(t, client, http.MethodGet, collection+filter, "", nil, nil, 200), "retained")
	checkTimerIDs(t, request(t, client, http.MethodDelete, collection+filter, "", nil, nil, 200), "retained")
	checkTimerIDs(t, request(t, client, http.MethodGet, collection+"?expired-filter=null", "", nil, nil, 200), "other")
	request(t, client, http.MethodGet, collection+"/retained", "", nil, nil, 404)
	create("immediate", context.Timer{Expires: time.Now().Add(-time.Second)})
	request(t, client, http.MethodGet, collection+"/immediate", "", nil, nil, 404)
	retainShort := uint32(1)
	create("purge", context.Timer{Expires: time.Now().Add(-time.Second / 2), DeleteAfter: &retainShort})
	deadline := time.Now().Add(3 * time.Second)
	for {
		response, err := client.Get(collection + "/purge")
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if response.StatusCode == 404 {
			break
		}
		if response.StatusCode != 200 || time.Now().After(deadline) {
			t.Fatalf("timer not purged: HTTP %d", response.StatusCode)
		}
		time.Sleep(20 * time.Millisecond)
	}
	select {
	case event := <-notices:
		t.Fatalf("unexpected duplicate, stopped or replaced timer notification: %+v", event)
	default:
	}
}

func assertEmptyTimerBody(t *testing.T, response *http.Response) {
	t.Helper()
	body, err := io.ReadAll(response.Body)
	if err != nil || len(body) != 0 {
		t.Fatalf("expected empty body, got %q (%v)", body, err)
	}
}

func checkTimer(t *testing.T, response *http.Response, want context.Timer) {
	t.Helper()
	var got context.Timer
	if err := json.NewDecoder(response.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if string(mustJSON(t, got)) != string(mustJSON(t, want)) {
		t.Fatalf("got %s, want %s", mustJSON(t, got), mustJSON(t, want))
	}
}

func checkTimerIDs(t *testing.T, response *http.Response, want ...string) {
	t.Helper()
	var got struct {
		IDs []string `json:"timerIds"`
	}
	if err := json.NewDecoder(response.Body).Decode(&got); err != nil || !slices.Equal(got.IDs, want) {
		t.Fatalf("got %v, want %v (%v)", got.IDs, want, err)
	}
}
