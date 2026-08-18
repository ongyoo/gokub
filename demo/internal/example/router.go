package example

import "github.com/gin-gonic/gin"

// SetRoutes attaches the resource endpoints to the router group, applying any
// group-scoped middleware passed by the caller.
func SetRoutes(group *gin.RouterGroup, h Handler, middlewares ...gin.HandlerFunc) {
	group.Use(middlewares...)
	group.GET("", h.List)
	group.POST("", h.Create)
	group.GET("/:id", h.Get)
	group.PATCH("/:id", h.Update)
	group.DELETE("/:id", h.Delete)
}
