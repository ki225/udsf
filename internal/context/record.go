package context

import "time"

type RecordKey struct {
	RealmID   string
	StorageID string
	RecordID  string
}

type RecordMeta struct {
	Tags map[string][]string `json:"tags,omitempty"`
	// TS 29.598 clause 6.1.6.2.3: ttl is the Record expiry DateTime.
	TTL               *time.Time `json:"ttl,omitempty"`
	CallbackReference string     `json:"callbackReference,omitempty"`
}

type Record struct {
	Location   string
	Revision   string
	ModifiedAt time.Time
	MetaID     string
	Meta       RecordMeta
	Blocks     []Block
}

type Block struct {
	ID          string
	ContentType string
	Value       []byte
}
