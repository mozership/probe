package mask

import "strings"

// sensitiveKeys are header and parameter names whose values are credentials
// whatever they contain. A token obtained at run time, such as one returned by
// a login step, is never declared as a secret, but it reaches the target
// through one of these headers; a password written in a step's `with` need
// not be declared either. Their values are hidden wherever they are shown.
// cookies holds the cookies the http action sends and receives, by name, and
// credentials what an embedded job hid, for the run that embeds it to hide.
var sensitiveKeys = map[string]bool{
	"authorization":       true,
	"proxy-authorization": true,
	"cookie":              true,
	"set-cookie":          true,
	"cookies":             true,
	"password":            true,
	"key_passphrase":      true,
	"secret_access_key":   true,
	"session_token":       true,
	"credentials":         true,
}

// dsnKey names the parameter that holds a database URL. Only the password in
// it is a credential: the rest says which database was used, so it stays
// visible.
const dsnKey = "dsn"

// urlKey names the parameter that holds the URL an action connects to. It
// may carry a password as a database URL does, as redis://user:password@host
// does, and that password is hidden in the same way. Unlike a dsn it is not
// taken to hold a credential as a whole, since most URLs hold none and what
// is written there is worth showing in a message.
const urlKey = "url"

// holdsURL reports whether the parameter named key holds a URL whose
// password is a credential.
func holdsURL(key string) bool {
	k := strings.ToLower(key)
	return k == dsnKey || k == urlKey
}

// HoldsCredential reports whether the parameter or header named key holds a
// credential, whole or, as a database URL does, in part. A message about such
// a value, such as why its template could not be evaluated, must not show
// what was written there.
func HoldsCredential(key string) bool {
	k := strings.ToLower(key)
	return sensitiveKeys[k] || k == dsnKey
}

// HoldsURL reports whether the parameter named key holds a URL whose
// password is a credential, as dsn and url do.
func HoldsURL(key string) bool {
	return holdsURL(key)
}

// basicAuthKey names the parameter of the http action that holds the username
// and password of HTTP Basic authentication. The action sends them in an
// Authorization header it builds itself, so the value of that header is never
// in the parameters the masker learns from, and is worked out here.
const basicAuthKey = "basic_auth"

// authKeys are the headers whose value is a scheme and the credentials after
// it, as Bearer <token> is.
var authKeys = map[string]bool{"authorization": true, "proxy-authorization": true}

// queryCredentialKeys are names of query parameters whose values are
// credentials, matched whatever their case: those of sensitiveKeys, and
// those that carry a password, a token or a signature in a URL, as OAuth,
// presigned S3 and GCS URLs, and Azure shared access signatures do. A
// generic key is left out: it more often names something else.
var queryCredentialKeys = func() []string {
	keys := []string{
		"passwd", "pass", "pwd", "secret", "client_secret",
		"token", "access_token", "refresh_token", "id_token",
		"api_key", "apikey",
		"x-amz-security-token", "x-amz-signature", "x-goog-signature", "sig",
	}
	for k := range sensitiveKeys {
		keys = append(keys, k)
	}
	return keys
}()

// isQueryCredential reports whether the query parameter named key holds a
// credential. It is called for every parameter of every URL in the output,
// so it compares lengths before letters and does not allocate.
func isQueryCredential(key string) bool {
	for _, k := range queryCredentialKeys {
		if len(k) == len(key) && strings.EqualFold(k, key) {
			return true
		}
	}
	return false
}
