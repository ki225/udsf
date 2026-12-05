package sbi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const recordBasePath = "/nudsf-dr/v1"

func (s *Server) routes() *gin.Engine {
	router := gin.New()
	router.UseEscapedPath = true
	router.UnescapePathValues = false
	router.RedirectTrailingSlash = false
	router.HandleMethodNotAllowed = true
	router.Use(gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, recovered any) {
		s.log.Error("SBI request panic", "error", recovered)
		c.Abort()
		if !c.Writer.Written() {
			problem(c, http.StatusInternalServerError, "", "an internal error occurred")
		}
	}))
	record := recordBasePath + "/:realmId/:storageId/records/:recordId"
	router.PUT(record, s.putRecord)
	router.GET(record, s.getRecord)
	router.DELETE(record, s.deleteRecord)
	s.timers.routes(router)

	apiMethods := map[string]map[string]bool{
		recordBasePath: {},
		timerBasePath:  {},
	}
	for _, route := range router.Routes() {
		if methods := apiMethods[sbiAPIPath(route.Path)]; methods != nil {
			methods[route.Method] = true
		}
	}
	fallback := func(c *gin.Context) {
		methods := apiMethods[sbiAPIPath(c.Request.URL.EscapedPath())]
		switch {
		case methods != nil && !methods[c.Request.Method]:
			c.Writer.Header().Del("Allow")
			problem(c, http.StatusNotImplemented, "", "method is not supported by this SBI API")
		case c.Writer.Status() == http.StatusMethodNotAllowed:
			// Gin sets Allow from the methods registered on the matching resource.
			problem(c, http.StatusMethodNotAllowed, "", "method is not supported for this resource")
		default:
			problem(c, http.StatusNotFound, "", "unknown resource")
		}
	}
	router.NoRoute(fallback)
	router.NoMethod(fallback)
	return router
}

func sbiAPIPath(path string) string {
	service, resource, found := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	if !found {
		return ""
	}
	version, _, _ := strings.Cut(resource, "/")
	return "/" + service + "/" + version
}
