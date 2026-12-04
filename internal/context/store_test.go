package context

import (
	"bytes"
	"sync"
	"testing"
)

func TestStoreConcurrentCreateAndReplace(t *testing.T) {
	store := NewStore()
	key := RecordKey{RealmID: "lab", StorageID: "a", RecordID: "ue"}
	var wg sync.WaitGroup
	start := make(chan struct{})
	created := make(chan bool, 2)
	for _, value := range []string{"first", "second"} {
		wg.Go(func() {
			<-start
			_, existed := store.Put(key, Record{Blocks: []Block{{Value: []byte(value)}}})
			created <- !existed
		})
	}
	close(start)
	wg.Wait()
	if <-created == <-created {
		t.Fatal("exactly one concurrent PUT must create the record")
	}
	record, ok := store.Get(key)
	if !ok || len(record.Blocks) != 1 {
		t.Fatalf("unexpected record: %+v", record)
	}
	value := record.Blocks[0].Value
	if !bytes.Equal(value, []byte("first")) && !bytes.Equal(value, []byte("second")) {
		t.Fatalf("unexpected stored value: %q", value)
	}
	value[0] = 0
	stored, _ := store.Get(key)
	if stored.Blocks[0].Value[0] == 0 {
		t.Fatal("Get exposed the stored bytes")
	}
	other := key
	other.StorageID = "b"
	_, otherExisted := store.Put(other, record)
	previous, keyExisted := store.Put(key, Record{})
	if otherExisted || !keyExisted || len(previous.Blocks) != 1 {
		t.Fatal("PUT did not distinguish creation from replacement")
	}
	replaced, _ := store.Get(key)
	_, deleted := store.Delete(key)
	_, deletedAgain := store.Delete(key)
	if len(replaced.Blocks) != 0 || !deleted || deletedAgain {
		t.Fatal("unexpected replacement or deletion result")
	}
	if _, exists := store.Get(other); !exists {
		t.Fatal("deletion affected another storage")
	}
}
