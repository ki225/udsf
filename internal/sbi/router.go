package sbi

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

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
	router.NoRoute(func(c *gin.Context) {
		problem(c, http.StatusNotFound, "", "unknown resource")
	})
	router.NoMethod(func(c *gin.Context) {
		problem(c, http.StatusMethodNotAllowed, "", "method is not supported for this resource")
	})
	record := "/nudsf-dr/v1/:realmId/:storageId/records/:recordId"
	router.PUT(record, s.putRecord)
	router.GET(record, s.getRecord)
	router.DELETE(record, s.deleteRecord)
	return router
}
