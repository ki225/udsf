package sbi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/http"
	"net/textproto"
	"strings"

	"github.com/ki225/udsf/internal/context"
)

var errMediaType = errors.New("expected multipart/mixed")

func readRecord(request *http.Request) (context.Record, error) {
	var record context.Record
	outerType, _, _ := strings.Cut(request.Header.Get("Content-Type"), ";")
	if !strings.EqualFold(strings.TrimSpace(outerType), "multipart/mixed") {
		return record, errMediaType
	}
	_, params, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if err != nil || params["boundary"] == "" {
		return record, errors.New("invalid multipart Content-Type or missing boundary")
	}

	reader := multipart.NewReader(request.Body, params["boundary"])
	metaPart, err := reader.NextRawPart()
	if err != nil {
		return record, fmt.Errorf("read RecordMeta part: %w", err)
	}
	metaType, _, err := mime.ParseMediaType(metaPart.Header.Get("Content-Type"))
	metaID := metaPart.Header.Get("Content-Id")
	if err != nil || metaType != "application/json" || metaID == "" || containsControl(metaID) {
		return record, errors.New("first part must be application/json RecordMeta with Content-Id")
	}
	meta, err := readPart(metaPart)
	if err != nil {
		return record, fmt.Errorf("read RecordMeta body: %w", err)
	}
	if err := decodeMeta(meta, &record.Meta); err != nil {
		return record, err
	}
	record.MetaID = metaID

	seen := map[string]bool{metaID: true}
	for {
		part, err := reader.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return record, fmt.Errorf("read block part: %w", err)
		}
		id := part.Header.Get("Content-Id")
		if id == "" || containsControl(id) || seen[id] {
			return record, errors.New("block Content-Id must be present, unique and distinct from RecordMeta")
		}
		contentType := part.Header.Get("Content-Type")
		if _, _, err := mime.ParseMediaType(contentType); err != nil || containsControl(contentType) {
			return record, errors.New("block requires a valid Content-Type")
		}
		if part.Header.Get("Content-Transfer-Encoding") == "" {
			return record, errors.New("block requires Content-Transfer-Encoding")
		}
		value, err := readPart(part)
		if err != nil {
			return record, fmt.Errorf("read block: %w", err)
		}
		record.Blocks = append(record.Blocks, context.Block{ID: id, ContentType: contentType, Value: value})
		seen[id] = true
	}
	// Read any MIME epilogue so the limit applies to the entire request.
	if _, err := io.Copy(io.Discard, request.Body); err != nil {
		return record, fmt.Errorf("read multipart epilogue: %w", err)
	}
	return record, nil
}

func decodeMeta(data []byte, meta *context.RecordMeta) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
		return errors.New("RecordMeta must be a JSON object")
	}
	for name, value := range fields {
		switch name {
		case "ttl":
			if err := json.Unmarshal(value, &meta.TTL); err != nil || meta.TTL == nil || meta.TTL.IsZero() {
				return errors.New("RecordMeta ttl must be a valid DateTime")
			}
			continue
		case "callbackReference":
			if err := json.Unmarshal(value, &meta.CallbackReference); err != nil || meta.CallbackReference == "" {
				return errors.New("RecordMeta callbackReference must be a nonempty URI")
			}
			continue
		case "tags":
		default:
			return fmt.Errorf("unsupported RecordMeta field: %s", name)
		}
		var tags map[string][]*string
		if err := json.Unmarshal(value, &tags); err != nil || len(tags) == 0 {
			return errors.New("RecordMeta tags must be a nonempty map of string arrays")
		}
		meta.Tags = make(map[string][]string, len(tags))
		for tag, tagValues := range tags {
			if len(tagValues) == 0 {
				return errors.New("each RecordMeta tag must have at least one value")
			}
			for _, tagValue := range tagValues {
				if tagValue == nil {
					return errors.New("RecordMeta tag values must be strings")
				}
				meta.Tags[tag] = append(meta.Tags[tag], *tagValue)
			}
		}
	}
	if meta.CallbackReference != "" && meta.TTL == nil {
		return errors.New("RecordMeta callbackReference requires ttl")
	}
	return nil
}

func readPart(part *multipart.Part) ([]byte, error) {
	var reader io.Reader = part
	switch strings.ToLower(part.Header.Get("Content-Transfer-Encoding")) {
	case "", "binary", "7bit", "8bit":
	case "base64":
		reader = base64.NewDecoder(base64.StdEncoding, part)
	case "quoted-printable":
		reader = quotedprintable.NewReader(part)
	default:
		return nil, errors.New("unsupported Content-Transfer-Encoding")
	}
	return io.ReadAll(reader)
}

func encodeRecord(record context.Record) ([]byte, string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	// A stored revision uses a stable MIME representation for strong ETags.
	if record.Revision != "" {
		if err := writer.SetBoundary(recordBoundary(record.Revision)); err != nil {
			return nil, "", err
		}
	}
	meta, err := json.Marshal(record.Meta)
	if err != nil {
		return nil, "", err
	}
	metaID := record.MetaID
	if metaID == "" {
		metaID = "meta"
	}
	if err := writePart(writer, metaID, "application/json", "", meta); err != nil {
		return nil, "", err
	}
	for _, block := range record.Blocks {
		if err := writePart(writer, block.ID, block.ContentType, "binary", block.Value); err != nil {
			return nil, "", err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	return body.Bytes(), recordContentType(writer.Boundary()), nil
}

func recordBoundary(revision string) string { return "udsf-" + revision }

func recordContentType(boundary string) string {
	return mime.FormatMediaType("multipart/mixed", map[string]string{"boundary": boundary})
}

func writePart(writer *multipart.Writer, id, contentType, encoding string, value []byte) error {
	header := make(textproto.MIMEHeader)
	header.Set("Content-Id", id)
	header.Set("Content-Type", contentType)
	if encoding != "" {
		header.Set("Content-Transfer-Encoding", encoding)
	}
	part, err := writer.CreatePart(header)
	if err != nil {
		return err
	}
	_, err = part.Write(value)
	return err
}
