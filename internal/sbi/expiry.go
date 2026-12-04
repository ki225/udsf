package sbi

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ki225/udsf/internal/context"
)

type ExpiryPolicy struct {
	MaxTTL          time.Duration
	CallbackOrigins []string
}

func (p ExpiryPolicy) validateCallback(meta context.RecordMeta) error {
	if meta.CallbackReference == "" {
		return nil
	}
	callback, err := url.Parse(meta.CallbackReference)
	if err != nil || callback.Hostname() == "" || callback.User != nil || callback.Fragment != "" ||
		(callback.Scheme != "http" && callback.Scheme != "https") {
		return errors.New("callbackReference must be an absolute HTTP(S) URI without credentials or a fragment")
	}
	origin := callback.Scheme + "://" + callback.Host
	for _, allowed := range p.CallbackOrigins {
		if strings.EqualFold(origin, allowed) {
			return nil
		}
	}
	return errors.New("callbackReference origin is not allowed")
}

func NewExpiryNotifier(log *slog.Logger) func(context.Record) {
	protocols := new(http.Protocols)
	protocols.SetHTTP2(true)
	protocols.SetUnencryptedHTTP2(true)
	client := &http.Client{
		Transport:     &http.Transport{Protocols: protocols, IdleConnTimeout: 30 * time.Second},
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return func(record context.Record) {
		if err := sendExpiryNotification(client, record); err != nil {
			log.Warn("record expiry notification failed", "error", err)
		}
	}
}

func sendExpiryNotification(client *http.Client, record context.Record) error {
	body, contentType, err := encodeRecord(record)
	if err != nil {
		return fmt.Errorf("encode notification: %w", err)
	}
	request, err := http.NewRequest(http.MethodPost, record.Meta.CallbackReference, bytes.NewReader(body))
	if err != nil {
		return errors.New("could not construct callback request")
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Content-Location", record.Location)
	response, err := client.Do(request)
	if err != nil {
		// url.Error includes the callback URI, which can contain consumer-specific data.
		if urlErr, ok := err.(*url.Error); ok {
			return urlErr.Err
		}
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("callback returned HTTP %d", response.StatusCode)
	}
	return nil
}
