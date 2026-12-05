package sbi

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/ki225/udsf/internal/context"
)

type recordConditions struct {
	match, noneMatch               entityTags
	modifiedSince, unmodifiedSince time.Time
}

type entityTags struct {
	any    bool
	values []string
}

func parseRecordConditions(request *http.Request) (recordConditions, error) {
	var conditions recordConditions
	var err error
	conditions.match, err = parseEntityTags(request.Header.Values("If-Match"))
	if err != nil {
		return conditions, fmt.Errorf("invalid If-Match: %w", err)
	}
	conditions.noneMatch, err = parseEntityTags(request.Header.Values("If-None-Match"))
	if err != nil {
		return conditions, fmt.Errorf("invalid If-None-Match: %w", err)
	}
	// TS 29.598 clause 6.1.2.2.5: If-None-Match on PUT uses "*" to prevent overwrites.
	if request.Method == http.MethodPut && len(conditions.noneMatch.values) != 0 {
		return conditions, fmt.Errorf("If-None-Match on PUT must use *")
	}
	conditions.modifiedSince, _ = http.ParseTime(request.Header.Get("If-Modified-Since"))
	conditions.unmodifiedSince, _ = http.ParseTime(request.Header.Get("If-Unmodified-Since"))
	return conditions, nil
}

func parseEntityTags(lines []string) (entityTags, error) {
	var tags entityTags
	if len(lines) == 0 {
		return tags, nil
	}
	list := strings.Trim(strings.Join(lines, ","), " \t")
	if list == "*" {
		tags.any = true
		return tags, nil
	}
	for {
		value := strings.Trim(list, " \t")
		quoted := strings.TrimPrefix(value, "W/")
		if len(quoted) < 2 || quoted[0] != '"' {
			return tags, fmt.Errorf("expected an entity-tag")
		}
		end := strings.IndexByte(quoted[1:], '"') + 1
		if end == 0 || strings.ContainsAny(quoted[1:end], " \t") || containsControl(quoted[1:end]) {
			return tags, fmt.Errorf("invalid entity-tag")
		}
		tags.values = append(tags.values, value[:len(value)-len(quoted)+end+1])
		rest := strings.Trim(quoted[end+1:], " \t")
		if rest == "" {
			return tags, nil
		}
		if rest[0] != ',' {
			return tags, fmt.Errorf("expected a comma")
		}
		list = rest[1:]
	}
}

func (tags entityTags) present() bool {
	return tags.any || len(tags.values) != 0
}

func (tags entityTags) matches(record context.Record, exists, weak bool) bool {
	if !exists {
		return false
	}
	if tags.any {
		return true
	}
	for _, tag := range tags.values {
		if weak {
			tag = strings.TrimPrefix(tag, "W/")
		}
		if tag == recordETag(record) {
			return true
		}
	}
	return false
}

// TS 29.598 clause 6.1.2.2.6: If-Match checks the current entity tag for conditional writes.
func (c recordConditions) matchesCurrent(record context.Record, exists bool) bool {
	if c.match.present() {
		return c.match.matches(record, exists, false)
	}
	return !exists || c.unmodifiedSince.IsZero() ||
		!record.ModifiedAt.Truncate(time.Second).After(c.unmodifiedSince)
}

func (c recordConditions) allowMutation(record context.Record, exists bool) bool {
	return c.matchesCurrent(record, exists) && !c.noneMatch.matches(record, exists, true)
}

// TS 29.598 clause 6.1.2.2.8 and Annex A.2: A conditional Record GET may return HTTP 304.
func (c recordConditions) readStatus(record context.Record) int {
	if !c.matchesCurrent(record, true) {
		return http.StatusPreconditionFailed
	}
	if c.noneMatch.present() {
		if c.noneMatch.matches(record, true, true) {
			return http.StatusNotModified
		}
	} else if !c.modifiedSince.IsZero() && !record.ModifiedAt.Truncate(time.Second).After(c.modifiedSince) {
		return http.StatusNotModified
	}
	return http.StatusOK
}

func recordETag(record context.Record) string {
	return "\"" + record.Revision + "\""
}

// TS 29.598 clause 6.1.2.2.9: Send ETag and Last-Modified together.
func setRecordValidators(c *gin.Context, record context.Record) {
	c.Header("ETag", recordETag(record))
	c.Header("Last-Modified", record.ModifiedAt.Format(http.TimeFormat))
}
