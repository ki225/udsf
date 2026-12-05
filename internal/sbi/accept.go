package sbi

import (
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

func acceptsResponse(c *gin.Context, contentType string) bool {
	c.Writer.Header().Add("Vary", "Accept")
	accept := c.Request.Header.Values("Accept")
	if len(accept) == 0 {
		return true
	}

	media, representationParams, _ := mime.ParseMediaType(contentType)
	majorType, _, _ := strings.Cut(media, "/")
	bestRank, bestParams, bestQuality := -1, -1, 0.0
	for _, item := range splitMediaRanges(strings.Join(accept, ",")) {
		mediaRange, params, err := mime.ParseMediaType(strings.TrimSpace(item))
		if err != nil {
			continue
		}
		var rank int
		switch mediaRange {
		case media:
			rank = 2
		case majorType + "/*":
			rank = 1
		case "*/*":
		default:
			continue
		}
		quality := 1.0
		if q, present := params["q"]; present {
			quality, err = strconv.ParseFloat(q, 64)
			if err != nil || !(quality >= 0 && quality <= 1) {
				continue
			}
			delete(params, "q")
		}
		if !matchesMediaParams(params, representationParams) {
			continue
		}
		if rank > bestRank || (rank == bestRank && (len(params) > bestParams ||
			(len(params) == bestParams && quality > bestQuality))) {
			bestRank, bestParams, bestQuality = rank, len(params), quality
		}
	}

	if bestQuality > 0 {
		return true
	}
	problem(c, http.StatusNotAcceptable, "", "the available response media type is "+media)
	return false
}

func matchesMediaParams(params, representation map[string]string) bool {
	for name, value := range params {
		actual, exists := representation[name]
		if !exists {
			return false
		}
		if name == "charset" {
			if !strings.EqualFold(value, actual) {
				return false
			}
		} else if value != actual {
			return false
		}
	}
	return true
}

func splitMediaRanges(value string) []string {
	var ranges []string
	var quoted, escaped bool
	start := 0
	for i, char := range value {
		switch {
		case escaped:
			escaped = false
		case quoted && char == '\\':
			escaped = true
		case char == '"':
			quoted = !quoted
		case !quoted && char == ',':
			ranges = append(ranges, value[start:i])
			start = i + 1
		}
	}
	return append(ranges, value[start:])
}
