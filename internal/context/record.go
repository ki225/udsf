package context

type RecordKey struct {
	RealmID   string
	StorageID string
	RecordID  string
}

type RecordMeta struct {
	Tags map[string][]string `json:"tags,omitempty"`
}

type Record struct {
	MetaID string
	Meta   RecordMeta
	Blocks []Block
}

type Block struct {
	ID          string
	ContentType string
	Value       []byte
}
