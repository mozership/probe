package http

import (
	"errors"
	"fmt"
	hp "net/http"
	"net/url"
	"path"
	"strings"
)

// httpMethods are the methods a step can give as a shorthand key, in
// lower case.
var httpMethods = []string{
	hp.MethodGet,
	hp.MethodHead,
	hp.MethodPost,
	hp.MethodPut,
	hp.MethodPatch,
	hp.MethodDelete,
	hp.MethodConnect,
	hp.MethodOptions,
	hp.MethodTrace,
}

// hasShorthand reports whether m gives the method and the path in one key,
// as get: /version does.
func hasShorthand(m map[string]any) bool {
	for _, method := range httpMethods {
		if _, ok := m[strings.ToLower(method)]; ok {
			return true
		}
	}
	return false
}

// ResolveMethodAndURL turns a method shorthand in data, as get: /users, into
// method and url. A path is joined to the url data gives, and its query
// replaces the url's; a full URL replaces the url.
func ResolveMethodAndURL(data map[string]any) error {
	var given []string
	for _, method := range httpMethods {
		if _, ok := data[strings.ToLower(method)]; ok {
			given = append(given, strings.ToLower(method))
		}
	}
	if len(given) == 0 {
		return nil
	}
	if len(given) > 1 {
		return fmt.Errorf("%s are given, counting the defaults, and only one method shorthand can be", strings.Join(given, " and "))
	}
	shorthand := given[0]
	if m, ok := data["method"].(string); ok && !strings.EqualFold(m, shorthand) {
		return fmt.Errorf("%s and method: %s are given, counting the defaults, and the shorthand sets the method", shorthand, m)
	}

	route, ok := data[shorthand].(string)
	if !ok {
		return fmt.Errorf("method field %s must be a string", shorthand)
	}
	data["method"] = strings.ToUpper(shorthand)
	delete(data, shorthand)

	if strings.HasPrefix(route, "http://") || strings.HasPrefix(route, "https://") {
		data["url"] = route
		return nil
	}

	baseURLValue, ok := data["url"]
	if !ok {
		return errors.New("url is missing for relative path")
	}
	baseURL, ok := baseURLValue.(string)
	if !ok {
		return fmt.Errorf("base URL must be a string")
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return err
	}
	routeURL, err := url.Parse(route)
	if err != nil {
		return fmt.Errorf("invalid route: %w", err)
	}
	u.Path = path.Join(u.Path, routeURL.Path)
	if routeURL.RawQuery != "" {
		u.RawQuery = routeURL.RawQuery
	}
	data["url"] = u.String()
	return nil
}

// unixSocketURL is the URL a request over a Unix socket is sent to when the
// step gives a path alone, as get: /version: the host is only what the
// Host header carries, so localhost stands for it.
const unixSocketURL = "http://localhost"
