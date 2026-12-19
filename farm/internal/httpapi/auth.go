package httpapi

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

func requireBearerToken(expected string, next http.HandlerFunc) http.HandlerFunc {
	expectedBytes := []byte(expected)
	return func(w http.ResponseWriter, r *http.Request) {
		authz := strings.TrimSpace(r.Header.Get("Authorization"))
		const prefix = "Bearer "
		if len(authz) <= len(prefix) || !strings.EqualFold(authz[:len(prefix)], prefix) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "missing or malformed bearer token")
			return
		}
		token := strings.TrimSpace(authz[len(prefix):])
		if subtle.ConstantTimeCompare([]byte(token), expectedBytes) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid bearer token")
			return
		}
		next(w, r)
	}
}
