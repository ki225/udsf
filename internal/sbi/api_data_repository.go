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

func (s *Server) putRecord(c *gin.Context) {
	key, ok := recordRequest(c)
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
	if !s.processor.PutRecord(key, record) {
		c.Status(http.StatusNoContent)
		return
	}
	location := url.URL{Scheme: "http", Host: c.Request.Host, Path: c.Request.URL.Path, RawPath: c.Request.URL.RawPath}
	c.Header("Location", location.String())
	s.sendRecord(c, http.StatusCreated, record)
}

func (s *Server) getRecord(c *gin.Context) {
	key, ok := recordRequest(c)
	if !ok {
		return
	}
	record, found := s.processor.GetRecord(key)
	if !found {
		recordNotFound(c)
		return
	}
	s.sendRecord(c, http.StatusOK, record)
}

func (s *Server) deleteRecord(c *gin.Context) {
	key, ok := recordRequest(c)
	if !ok {
		return
	}
	if !s.processor.DeleteRecord(key) {
		recordNotFound(c)
		return
	}
	c.Status(http.StatusNoContent)
}

func recordRequest(c *gin.Context) (context.RecordKey, bool) {
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		problem(c, http.StatusBadRequest, "", "invalid query string")
		return context.RecordKey{}, false
	}
	for name, values := range query {
		if name != "supported-features" || len(values) != 1 || !validSupportedFeatures(values[0]) {
			problem(c, http.StatusBadRequest, "", "invalid or unsupported query option: "+name)
			return context.RecordKey{}, false
		}
	}
	// Single-record responses do not define a SupportedFeatures field.
	// This server implements none of the optional features in TS 29.598 §6.1.8.
	for _, field := range []string{"If-Match", "If-None-Match", "If-Modified-Since", "If-Unmodified-Since", "If-Range", "Range"} {
		if len(c.Request.Header.Values(field)) != 0 {
			problem(c, http.StatusBadRequest, "", "unsupported request header: "+field)
			return context.RecordKey{}, false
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
			return context.RecordKey{}, false
		}
		*field.target = value
	}
	return key, true
}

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
