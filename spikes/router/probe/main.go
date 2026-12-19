// Serve the packaged probe through the frozen handler on an ephemeral port.
package main

import (
	"fmt"
	"io"
	"net/http/httptest"
	"os"

	"github.com/gin-gonic/gin"

	"server/internal/api"
)

func main() {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	api.RegisterSPA(router, os.Args[1])
	srv := httptest.NewServer(router)
	defer srv.Close()
	fmt.Println(srv.URL)
	// The browser driver closes stdin when its checks finish.
	_, _ = io.Copy(io.Discard, os.Stdin)
}
