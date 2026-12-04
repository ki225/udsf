package context

import "time"

type RecordKey struct {
	RealmID   string
	StorageID string
	RecordID  string
}

type RecordMeta struct {
	Tags map[string][]string `json:"tags,omitempty"`
}

type Record struct {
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
