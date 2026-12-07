package api

import (
	_ "embed"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

//go:embed web/index.html
var indexHTML []byte

func serveUI(c *gin.Context) {
	renderUI(c, "")
}

func (s *Server) serveUI(c *gin.Context) {
	id := ""
	if len(s.sites) == 1 {
		id = s.sites[0].ID
	}
	renderUI(c, id)
}

func renderUI(c *gin.Context, siteID string) {
	page := strings.ReplaceAll(string(indexHTML), "__SITE_ID__", siteID)
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(page))
}
