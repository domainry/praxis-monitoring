package operatorstate

import (
	"regexp"
	"strings"
)

var credentialMaterialPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(bearer|basic)\s+[a-z0-9._~+/=-]{16,}`),
	regexp.MustCompile(`(?i)(api[_-]?key|access[_-]?token|refresh[_-]?token|secret([_-]?key)?|password|authorization)\s*[:=]\s*["']?[a-z0-9._~+/=-]{12,}`),
	regexp.MustCompile(`(sk-(proj-|ant-[A-Za-z0-9_-]*-)?[A-Za-z0-9_-]{20,}|gh[pousr]_[A-Za-z0-9]{20,}|xox[baprs]-[A-Za-z0-9-]{20,}|AIza[0-9A-Za-z_-]{30,}|(AKIA|ASIA)[A-Z0-9]{16})`),
	regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`),
}

func containsCredentialMaterial(value string) bool {
	upper := strings.ToUpper(value)
	if strings.Contains(upper, "-----BEGIN") && (strings.Contains(upper, "PRIVATE KEY-----") || strings.Contains(upper, "PGP PRIVATE KEY BLOCK-----")) {
		return true
	}
	for _, pattern := range credentialMaterialPatterns {
		if pattern.MatchString(value) {
			return true
		}
	}
	return false
}
