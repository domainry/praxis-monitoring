package browseridentity

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/domainry/domainry-foundation/httpresponse"
	identitybrowser "github.com/domainry/domainry-identity-sdk/browsergateway"
)

const BasePath = "/api/monitoring/v1/auth"

func NewRoutes(gateway *identitybrowser.Gateway) (http.Handler, error) {
	if gateway == nil {
		return nil, errors.New("monitoring browser Identity gateway is required")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+BasePath+"/callback", authorizationCallback)
	mux.HandleFunc("POST "+BasePath+"/code/exchange", gateway.ExchangeAuthorizationCode)
	mux.HandleFunc("POST "+BasePath+"/refresh", gateway.Refresh)
	mux.HandleFunc("POST "+BasePath+"/logout", gateway.Logout)
	mux.HandleFunc("/", func(response http.ResponseWriter, _ *http.Request) {
		writeError(response, http.StatusNotFound, "not_found")
	})
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		setSecurityHeaders(response.Header())
		mux.ServeHTTP(response, request)
	}), nil
}

func authorizationCallback(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	code, state := query["code"], query["state"]
	if len(query) != 2 || len(code) != 1 || len(state) != 1 || !safeAuthorizationValue(code[0], 2048) || !safeAuthorizationValue(state[0], 512) {
		writeError(response, http.StatusBadRequest, "authorization_callback_invalid")
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

func safeAuthorizationValue(value string, maximum int) bool {
	if value = strings.TrimSpace(value); value == "" || len(value) > maximum || !utf8.ValidString(value) {
		return false
	}
	for _, character := range value {
		if character <= 0x20 || character == 0x7f {
			return false
		}
	}
	return true
}

func setSecurityHeaders(headers http.Header) {
	headers.Set("Cache-Control", "no-store")
	headers.Set("Content-Security-Policy", "default-src 'none'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
	headers.Set("Referrer-Policy", "no-referrer")
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("X-Frame-Options", "DENY")
}

func writeError(response http.ResponseWriter, status int, code string) {
	httpresponse.WriteError(response, nil, httpresponse.Failure{Status: status, Code: "monitoring." + code, Message: code})
}
