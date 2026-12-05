package sbi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"unicode"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/ki225/udsf/internal/context"
)

const maxRecordBody = 8 << 20

// TS 29.598 clause 6.1.3.3.3.2: On replacement, get-previous requests HTTP 200
// with the previous Record. An ordinary replacement returns HTTP 204.
func (s *Server) putRecord(c *gin.Context) {
	key, options, ok := recordRequest(c)
	if !ok {
		return
	}
	if c.Request.ContentLength > maxRecordBody {
		problem(c, http.StatusRequestEntityTooLarge, "", "record body exceeds 8 MiB")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxRecordBody)
	record, err := readRecord(c.Request)
	if err != nil {
		var sizeError *http.MaxBytesError
		switch {
		case errors.As(err, &sizeError):
			problem(c, http.StatusRequestEntityTooLarge, "", "record body exceeds 8 MiB")
		case errors.Is(err, errMediaType):
			problem(c, http.StatusUnsupportedMediaType, "", err.Error())
		default:
			problem(c, http.StatusBadRequest, "", err.Error())
		}
		return
	}
	if err := s.expiry.validateCallback(record.Meta); err != nil {
		problem(c, http.StatusBadRequest, "", err.Error())
		return
	}
	location := url.URL{Scheme: "http", Host: c.Request.Host, Path: c.Request.URL.Path, RawPath: c.Request.URL.RawPath}
	record.Location = location.String()
	result := s.processor.PutRecord(key, record, options.conditions.allowMutation, s.expiry.MaxTTL, options.getPrevious)
	if result.TTLRejected {
		problem(c, http.StatusForbidden, "TTL_VALUE_NOT_ALLOWED", "requested ttl exceeds the configured maximum")
		return
	}
	if !result.Applied {
		s.preconditionFailed(c, options, result)
		return
	}
	if result.Existed {
		if options.getPrevious {
			s.sendRecord(c, http.StatusOK, result.Previous)
			return
		}
		// TS 29.598 clause 5.2.2.4.2: When policy caps the TTL on update,
		// return HTTP 200 with the resulting Record.
		if result.TTLAdjusted {
			s.sendRecord(c, http.StatusOK, result.Current)
			return
		}
		c.Status(http.StatusNoContent)
		return
	}
	c.Header("Location", result.Current.Location)
	s.sendRecord(c, http.StatusCreated, result.Current)
}

func (s *Server) getRecord(c *gin.Context) {
	key, options, ok := recordRequest(c)
	if !ok {
		return
	}
	record, found := s.processor.GetRecord(key)
	if !found {
		recordNotFound(c)
		return
	}
	setRecordValidators(c, record)
	if status := options.conditions.readStatus(record); status != http.StatusOK {
		c.Status(status)
		return
	}
	s.sendRecord(c, http.StatusOK, record)
}

// TS 29.598 clause 6.1.3.3.3.3: With get-previous, return the deleted Record
// in HTTP 200. An ordinary deletion returns HTTP 204.
func (s *Server) deleteRecord(c *gin.Context) {
	key, options, ok := recordRequest(c)
	if !ok {
		return
	}
	result := s.processor.DeleteRecord(key, options.conditions.allowMutation)
	if !result.Existed {
		recordNotFound(c)
		return
	}
	if !result.Applied {
		s.preconditionFailed(c, options, result)
		return
	}
	if options.getPrevious {
		s.sendRecord(c, http.StatusOK, result.Previous)
		return
	}
	c.Status(http.StatusNoContent)
}

type recordOptions struct {
	getPrevious bool
	conditions  recordConditions
}

func recordRequest(c *gin.Context) (context.RecordKey, recordOptions, bool) {
	var options recordOptions
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		problem(c, http.StatusBadRequest, "", "invalid query string")
		return context.RecordKey{}, options, false
	}
	for name, values := range query {
		if options.parseQueryOption(c.Request.Method, name, values) {
			continue
		}
		problem(c, http.StatusBadRequest, "", "invalid or unsupported query option: "+name)
		return context.RecordKey{}, options, false
	}
	options.conditions, err = parseRecordConditions(c.Request)
	if err != nil {
		problem(c, http.StatusBadRequest, "", err.Error())
		return context.RecordKey{}, options, false
	}
	for _, field := range []string{"If-Range", "Range"} {
		if len(c.Request.Header.Values(field)) != 0 {
			problem(c, http.StatusBadRequest, "", "unsupported request header: "+field)
			return context.RecordKey{}, options, false
		}
	}
	var key context.RecordKey
	for _, field := range []struct {
		name   string
		target *string
	}{{"realmId", &key.RealmID}, {"storageId", &key.StorageID}, {"recordId", &key.RecordID}} {
		value, err := url.PathUnescape(c.Param(field.name))
		if err != nil || value == "" || !utf8.ValidString(value) || containsControl(value) {
			problem(c, http.StatusBadRequest, "", "invalid "+field.name)
			return context.RecordKey{}, options, false
		}
		*field.target = value
	}
	return key, options, true
}

func (options *recordOptions) parseQueryOption(method, name string, values []string) bool {
	if len(values) != 1 {
		return false
	}
	value := values[0]
	switch name {
	case "get-previous":
		if (method != http.MethodPut && method != http.MethodDelete) || (value != "true" && value != "false") {
			return false
		}
		options.getPrevious = value == "true"
		return true
	case "supported-features":
		// TS 29.598 clause 6.1.8: Negotiate optional feature bits using TS 29.500 clause 6.6.
		// TS 29.598 Annex A.2: Single-Record responses have no SupportedFeatures field.
		// This implementation supports zero optional bits.
		return validSupportedFeatures(value)
	default:
		return false
	}
}

// TS 29.571 clause 5.2.2: SupportedFeatures is a hexadecimal bitmask string.
func validSupportedFeatures(value string) bool {
	if value == "" {
		return false
	}
	for _, digit := range value {
		if !('0' <= digit && digit <= '9' || 'a' <= digit && digit <= 'f' || 'A' <= digit && digit <= 'F') {
			return false
		}
	}
	return true
}

func containsControl(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func (s *Server) sendRecord(c *gin.Context, status int, record context.Record) {
	body, contentType, err := encodeRecord(record)
	if err != nil {
		s.log.Error("encode record", "error", err)
		c.Writer.Header().Del("Location")
		problem(c, http.StatusInternalServerError, "", "could not encode record")
		return
	}
	c.Data(status, contentType, body)
}

// TS 29.598 clauses 6.1.3.3.3.2 and 6.1.3.3.3.3: On HTTP 412, include
// the stored Record when get-previous requests it and a Record exists.
func (s *Server) preconditionFailed(c *gin.Context, options recordOptions, result context.Mutation) {
	if options.getPrevious && result.Existed {
		s.sendRecord(c, http.StatusPreconditionFailed, result.Previous)
		return
	}
	c.Status(http.StatusPreconditionFailed)
}

func recordNotFound(c *gin.Context) {
	problem(c, http.StatusNotFound, "RECORD_NOT_FOUND", "record does not exist")
}

func problem(c *gin.Context, status int, cause, detail string) {
	body, _ := json.Marshal(struct {
		Status int    `json:"status"`
		Title  string `json:"title"`
		Cause  string `json:"cause,omitempty"`
		Detail string `json:"detail"`
	}{status, http.StatusText(status), cause, detail})
	c.Data(status, "application/problem+json", body)
}
