package server_test

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/server"
)

// TestOpenNotebooksKeepTheirCookies opens notebooks on several ports of one
// host in one browser and then reloads them in any order.
func TestOpenNotebooksKeepTheirCookies(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		// The jar has the cookie rules of a browser: cookies ignore the port.
		jar, err := cookiejar.New(nil)
		if err != nil {
			rt.Fatal(err)
		}

		visit := func(srv *server.Server, page *url.URL) int {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, page.String(), nil)
			for _, cookie := range jar.Cookies(page) {
				req.AddCookie(cookie)
			}

			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			jar.SetCookies(page, rec.Result().Cookies())

			return rec.Code
		}

		ports := rapid.SliceOfNDistinct(rapid.IntRange(1024, 65535), 2, 4, rapid.ID[int]).Draw(rt, "ports")
		notebooks := make([]*server.Server, len(ports))
		pages := make([]*url.URL, len(ports))

		for i, port := range ports {
			if notebooks[i], err = server.New(server.Config{Hub: server.NewHub()}); err != nil {
				rt.Fatal(err)
			}

			pages[i] = &url.URL{Scheme: "http", Host: "127.0.0.1:" + strconv.Itoa(port), Path: "/"}
			first := *pages[i]
			first.RawQuery = url.Values{server.TokenParam: {notebooks[i].Token()}}.Encode()

			if code := visit(notebooks[i], &first); code != http.StatusSeeOther {
				rt.Fatalf("first visit: status %d", code)
			}
		}

		for _, i := range rapid.Permutation(indexes(len(ports))).Draw(rt, "reloads") {
			if code := visit(notebooks[i], pages[i]); code != http.StatusOK {
				rt.Fatalf("reload of notebook %d: status %d", i, code)
			}
		}
	})
}

func indexes(n int) []int {
	list := make([]int, n)
	for i := range list {
		list[i] = i
	}

	return list
}
