package http

import (
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	hp "net/http"
	"strconv"
	"strings"

	"github.com/mozership/probe/internal/mapping"
	"github.com/mozership/probe/sdk"
)

// joinHeader returns h with the values of each header joined, as the result
// shows them, such as Accept: text/html, application/xml;q=0.9.
func joinHeader(h hp.Header) map[string]string {
	out := make(map[string]string, len(h))
	for k, v := range h {
		out[k] = strings.Join(v, ", ")
	}
	return out
}

// hasHeader reports whether h holds the header name, in any case.
func hasHeader(h map[string]string, name string) bool {
	for k := range h {
		if strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}

// setHeader sets the header name of h to value, in place of any it holds in
// another case, and returns h, made when it is nil.
func setHeader(h map[string]string, name, value string) map[string]string {
	if h == nil {
		h = make(map[string]string)
	}
	for k := range h {
		if strings.EqualFold(k, name) {
			delete(h, k)
		}
	}
	h[name] = value
	return h
}

// mergeHeaders merges custom headers with default headers, handling case-insensitive duplicates
// Custom headers override defaults when header names match (case-insensitive)
func mergeHeaders(defaultHeaders, customHeaders map[string]string) map[string]string {
	if customHeaders == nil {
		return defaultHeaders
	}

	result := make(map[string]string)

	// First, copy all default headers
	maps.Copy(result, defaultHeaders)

	// Then, add/override with custom headers, removing case-insensitive duplicates
	for customKey, customValue := range customHeaders {
		// Check if this custom header should override a default header
		var keyToRemove string
		for existingKey := range result {
			if strings.EqualFold(existingKey, customKey) {
				keyToRemove = existingKey
				break
			}
		}

		// Remove the existing header if found
		if keyToRemove != "" {
			delete(result, keyToRemove)
		}

		// Add the custom header
		result[customKey] = customValue
	}

	return result
}

// stepHeaders returns the headers the step gives in headers, with those that
// basic_auth, form or multipart, and trace_header stand for. basic_auth is
// taken out of m.
func stepHeaders(m map[string]any, contentType, traceHeader string, step sdk.Step) (map[string]string, error) {
	var customHeaders map[string]string
	if headersInterface, exists := m["headers"]; exists {
		if headers, ok := headersInterface.(map[string]string); ok {
			// A copy, since basic_auth, form and multipart change it.
			customHeaders = maps.Clone(headers)
		} else if headersInterfaceMap, ok := headersInterface.(map[string]any); ok {
			// A number such as Content-Length: 1024 is sent as its text.
			var err error
			customHeaders, err = mapping.StringMap(headersInterfaceMap)
			if err != nil {
				return nil, fmt.Errorf("%w in field 'headers'", err)
			}
		} else if headersInterface != nil {
			return nil, fmt.Errorf("headers must be a map of names to values, not %T", headersInterface)
		}
	}

	if auth, exists := m["basic_auth"]; exists {
		delete(m, "basic_auth")
		value, err := basicAuthHeader(auth)
		if err != nil {
			return nil, err
		}
		if hasHeader(customHeaders, "authorization") {
			return nil, errors.New("basic_auth and an authorization header cannot be given together")
		}
		customHeaders = setHeader(customHeaders, "authorization", value)
	}

	// The body built from form or multipart is sent with its own Content-Type,
	// which replaces one set for the job's other requests, such as JSON in
	// defaults; a multipart one also carries the boundary only it knows.
	if contentType != "" {
		customHeaders = setHeader(customHeaders, "content-type", contentType)
	}

	if traceHeader != "" {
		if hasHeader(customHeaders, traceHeader) {
			return nil, fmt.Errorf("trace_header and a %s header cannot be given together", traceHeader)
		}
		customHeaders = setHeader(customHeaders, traceHeader, traceValue(step))
	}

	return customHeaders, nil
}

// basicAuthHeader builds the value of an Authorization header for HTTP Basic
// authentication from basic_auth, a map of username and password, as RFC 7617
// defines it. A password may be a number, as a YAML value written without
// quotes is, and may be empty; a username may not hold a colon, which would
// end it early.
func basicAuthHeader(v any) (string, error) {
	auth, ok := v.(map[string]any)
	if !ok {
		return "", errors.New("basic_auth must be a map of username and password")
	}
	for k := range auth {
		if k != "username" && k != "password" {
			return "", fmt.Errorf("basic_auth takes username and password, not %s", k)
		}
	}
	username, err := basicAuthField(auth, "username")
	if err != nil {
		return "", err
	}
	if username == "" {
		return "", errors.New("basic_auth.username is required")
	}
	if strings.Contains(username, ":") {
		return "", errors.New("basic_auth.username must not contain a colon")
	}
	password, err := basicAuthField(auth, "password")
	if err != nil {
		return "", err
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password)), nil
}

// basicAuthField returns the field key of basic_auth as a string: a string
// as it is, a number or a boolean as written, and a missing one as empty.
func basicAuthField(auth map[string]any, key string) (string, error) {
	switch v := auth[key].(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case int, int64, uint64, bool:
		return fmt.Sprint(v), nil
	default:
		return "", fmt.Errorf("basic_auth.%s must be a string", key)
	}
}
