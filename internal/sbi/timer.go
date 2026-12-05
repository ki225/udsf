package sbi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"

	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/ki225/udsf/internal/context"
	"github.com/ki225/udsf/internal/sbi/processor"
)

const timerBasePath = "/nudsf-timer/v1"
const maxTimerBody = 1 << 20

type TimerService struct {
	processor       *processor.TimerProcessor
	callbackOrigins []string
}

func NewTimerService(p *processor.TimerProcessor, origins []string) *TimerService {
	return &TimerService{processor: p, callbackOrigins: origins}
}

func (s *TimerService) routes(router *gin.Engine) {
	collection := timerBasePath + "/:realmId/:storageId/timers"
	individual := collection + "/:timerId"
	router.GET(collection, s.findTimers)
	router.DELETE(collection, s.findTimers)
	router.PUT(individual, s.putTimer)
	router.PATCH(individual, s.patchTimer)
	router.GET(individual, s.getTimer)
	router.DELETE(individual, s.stopTimer)
}

func (s *TimerService) putTimer(c *gin.Context) {
	scope, id, _, ok := timerRequest(c, false)
	if !ok {
		return
	}
	body, ok := timerBody(c, "application/json")
	if !ok {
		return
	}
	timer, err := s.decodeTimer(body)
	if err != nil {
		problem(c, http.StatusBadRequest, "INVALID_MSG_FORMAT", err.Error())
		return
	}
	if s.processor.Put(scope, id, timer) {
		location := url.URL{Scheme: "http", Host: c.Request.Host, Path: c.Request.URL.Path, RawPath: c.Request.URL.RawPath}
		c.Header("Location", location.String())
		c.Status(http.StatusCreated)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *TimerService) getTimer(c *gin.Context) {
	scope, id, _, ok := timerRequest(c, false)
	if !ok {
		return
	}
	timer, err := s.processor.Get(scope, id)
	if err != nil {
		timerProblem(c, err)
		return
	}
	if acceptsResponse(c, "application/json; charset=utf-8") {
		c.JSON(http.StatusOK, timer)
	}
}

func (s *TimerService) stopTimer(c *gin.Context) {
	scope, id, _, ok := timerRequest(c, false)
	if !ok {
		return
	}
	if err := s.processor.Stop(scope, id); err != nil {
		timerProblem(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *TimerService) findTimers(c *gin.Context) {
	scope, _, filter, ok := timerRequest(c, true)
	if !ok {
		return
	}
	ids, err := s.processor.Find(scope, filter, c.Request.Method == http.MethodDelete)
	if err != nil {
		timerProblem(c, err)
		return
	}
	if len(ids) == 0 {
		c.Status(http.StatusNoContent)
		return
	}
	if c.Request.Method != http.MethodGet || acceptsResponse(c, "application/json; charset=utf-8") {
		c.JSON(http.StatusOK, struct {
			IDs []string `json:"timerIds"`
		}{IDs: ids})
	}
}

func timerRequest(c *gin.Context, collection bool) (context.TimerScope, string, context.TimerFilter, bool) {
	var scope context.TimerScope
	var id string
	var filter context.TimerFilter
	type param struct {
		name   string
		target *string
	}
	ids := []param{{"realmId", &scope.RealmID}, {"storageId", &scope.StorageID}}
	if !collection {
		ids = append(ids, param{"timerId", &id})
	}
	for _, item := range ids {
		decoded, err := url.PathUnescape(c.Param(item.name))
		if err != nil || decoded == "" || !utf8.ValidString(decoded) || containsControl(decoded) {
			problem(c, http.StatusBadRequest, "INVALID_QUERY_PARAM", "invalid "+item.name)
			return scope, id, filter, false
		}
		*item.target = decoded
	}
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err == nil {
		filter, err = parseTimerQuery(query, collection)
	}
	if err != nil {
		problem(c, http.StatusBadRequest, "INVALID_QUERY_PARAM", err.Error())
		return scope, id, filter, false
	}
	return scope, id, filter, true
}

func parseTimerQuery(query url.Values, collection bool) (context.TimerFilter, error) {
	var filter context.TimerFilter
	for name, values := range query {
		if len(values) != 1 {
			return filter, fmt.Errorf("duplicate query parameter %s", name)
		}
		value := values[0]
		switch {
		case name == "supported-features" && validSupportedFeatures(value):
			// R17 defines no optional feature bits for Nudsf_Timer.
		case name == "expired-filter" && collection && (value == "" || value == "null"):
			filter.ExpiredOnly = true
		case name == "filter" && collection:
			var comparison struct {
				Op    string  `json:"op"`
				Tag   *string `json:"tag"`
				Value *string `json:"value"`
			}
			decoder := json.NewDecoder(strings.NewReader(value))
			decoder.DisallowUnknownFields()
			if !json.Valid([]byte(value)) || decoder.Decode(&comparison) != nil || comparison.Op != "EQ" || comparison.Tag == nil || comparison.Value == nil {
				return filter, errors.New("filter must be an EQ SearchComparison with tag and value")
			}
			filter.Tag = &context.TimerTagComparison{Name: *comparison.Tag, Value: *comparison.Value}
		default:
			return filter, fmt.Errorf("invalid or unsupported query parameter %s", name)
		}
	}
	if collection && !filter.ExpiredOnly && filter.Tag == nil {
		return filter, errors.New("filter or expired-filter is required")
	}
	return filter, nil
}

func timerBody(c *gin.Context, expectedMedia string) ([]byte, bool) {
	media, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || media != expectedMedia {
		problem(c, http.StatusUnsupportedMediaType, "", "expected "+expectedMedia)
		return nil, false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxTimerBody)
	data, err := io.ReadAll(c.Request.Body)
	if err == nil {
		return data, true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		problem(c, http.StatusRequestEntityTooLarge, "", "timer request exceeds 1 MiB")
	} else {
		problem(c, http.StatusBadRequest, "INVALID_MSG_FORMAT", "cannot read request body")
	}
	return nil, false
}

func (s *TimerService) decodeTimer(data []byte) (context.Timer, error) {
	var timer context.Timer
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
		return timer, errors.New("Timer must be a JSON object")
	}
	for name, value := range fields {
		switch name {
		case "expires":
			if json.Unmarshal(value, &timer.Expires) != nil || string(value) == "null" {
				return timer, errors.New("expires must be an RFC 3339 date-time")
			}
		case "metaTags":
			var tags map[string][]*string
			if json.Unmarshal(value, &tags) != nil || len(tags) == 0 {
				return timer, errors.New("metaTags must be a nonempty map of string arrays")
			}
			timer.MetaTags = make(map[string][]string, len(tags))
			for key, values := range tags {
				if len(values) == 0 {
					return timer, errors.New("each metaTags array must contain at least one string")
				}
				for _, tag := range values {
					if tag == nil {
						return timer, errors.New("metaTags array items must be strings")
					}
					timer.MetaTags[key] = append(timer.MetaTags[key], *tag)
				}
			}
		case "callbackReference":
			if json.Unmarshal(value, &timer.CallbackReference) != nil || timer.CallbackReference == "" {
				return timer, errors.New("callbackReference must be a nonempty URI")
			}
			if err := validateCallback(timer.CallbackReference, s.callbackOrigins); err != nil {
				return timer, err
			}
		case "deleteAfter":
			if json.Unmarshal(value, &timer.DeleteAfter) != nil || timer.DeleteAfter == nil {
				return timer, errors.New("deleteAfter must be an unsigned integer in seconds")
			}
		default:
			return timer, fmt.Errorf("unexpected Timer field %s", name)
		}
	}
	if _, ok := fields["expires"]; !ok {
		return timer, errors.New("expires is required")
	}
	return timer, nil
}

func timerProblem(c *gin.Context, err error) {
	var cause string
	switch err {
	case context.ErrTimerRealmNotFound:
		cause = "REALM_NOT_FOUND"
	case context.ErrTimerStorageNotFound:
		cause = "STORAGE_NOT_FOUND"
	case context.ErrTimerNotFound:
		cause = "TIMER_NOT_FOUND"
	default:
		problem(c, http.StatusInternalServerError, "", "timer operation failed")
		return
	}
	problem(c, http.StatusNotFound, cause, err.Error())
}
