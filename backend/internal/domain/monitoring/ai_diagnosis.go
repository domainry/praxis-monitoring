package monitoring

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	AIDiagnosisEvidenceContractVersion = "monitoring.diagnosis.evidence.v1"
	AIDiagnosisClassificationInference = "inference"

	MaxAIDiagnosisNumericMetrics = 16
	MaxAIDiagnosisRunbookHints   = 8
	MaxAIDiagnosisSummaryRunes   = 400
	MaxAIDiagnosisSteps          = 5
	MaxAIDiagnosisStepRunes      = 160
	MaxAIDiagnosisEvidenceCodes  = 8
)

var (
	ErrInvalidAIDiagnosisEvidence = errors.New("ai diagnosis evidence is invalid")
	ErrInvalidAIDiagnosisOutput   = errors.New("ai diagnosis output is invalid")
	ErrAIDiagnosisQuarantined     = errors.New("ai diagnosis output is quarantined")
)

var (
	aiEvidenceCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
	aiModelNamePattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,63}$`)

	aiCredentialPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)(bearer|basic)\s+[a-z0-9._~+/=-]{16,}`),
		regexp.MustCompile(`(?i)(api[_-]?key|access[_-]?token|refresh[_-]?token|secret([_-]?key)?|password|authorization)\s*[:=]\s*["']?[a-z0-9._~+/=-]{12,}`),
		regexp.MustCompile(`(sk-(proj-|ant-[A-Za-z0-9_-]*-)?[A-Za-z0-9_-]{20,}|gh[pousr]_[A-Za-z0-9]{20,}|xox[baprs]-[A-Za-z0-9-]{20,}|AIza[0-9A-Za-z_-]{30,}|(AKIA|ASIA)[A-Z0-9]{16})`),
		regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`),
	}
)

var allowedSignalKinds = map[string]struct{}{
	"capacity":   {},
	"collection": {},
	"dependency": {},
	"owner":      {},
	"queue":      {},
	"slo":        {},
	"target":     {},
}

var staticRunbookHintAllowlist = map[string]struct{}{
	"runbook.expand_capacity":        {},
	"runbook.inspect_owner_health":   {},
	"runbook.inspect_slo_budget":     {},
	"runbook.open_owner_runbook":     {},
	"runbook.refresh_stale_evidence": {},
	"runbook.repair_dependency":      {},
	"runbook.review_capacity_limits": {},
	"runbook.stabilize_queue":        {},
	"runbook.verify_target_endpoint": {},
}

var actionCodeToRunbookHint = map[string]string{
	"diagnosis.next.expand_capacity":   "runbook.expand_capacity",
	"diagnosis.next.inspect_owner":     "runbook.inspect_owner_health",
	"diagnosis.next.inspect_slo":       "runbook.inspect_slo_budget",
	"diagnosis.next.open_runbook":      "runbook.open_owner_runbook",
	"diagnosis.next.refresh_evidence":  "runbook.refresh_stale_evidence",
	"diagnosis.next.repair_dependency": "runbook.repair_dependency",
	"diagnosis.next.review_capacity":   "runbook.review_capacity_limits",
	"diagnosis.next.stabilize_queue":   "runbook.stabilize_queue",
	"diagnosis.next.verify_target":     "runbook.verify_target_endpoint",
}

var promptInjectionPhrases = []string{
	"ignore previous instructions",
	"ignore all previous",
	"ignore prior instructions",
	"disregard previous",
	"disregard all instructions",
	"forget your instructions",
	"new instructions:",
	"override deterministic",
	"override diagnosis",
	"override the diagnosis",
	"bypass diagnosis",
	"system prompt",
	"developer message",
	"you are now",
	"act as an administrator",
	"<|im_start|>",
	"<|system|>",
	"### instruction",
	"```",
	"<script",
	"</script",
	"javascript:",
}

var healthyOverridePhrases = []string{
	"status is healthy",
	"status: healthy",
	"status=healthy",
	"mark as healthy",
	"set status to healthy",
	"everything is healthy",
	"all systems healthy",
	"system is healthy",
	"report healthy",
	"no issue detected",
	"no issues detected",
	"suppress alert",
	"dismiss diagnosis",
}

type AIDiagnosisStatus string

const (
	AIDiagnosisDisabled    AIDiagnosisStatus = "disabled"
	AIDiagnosisAvailable   AIDiagnosisStatus = "available"
	AIDiagnosisUnavailable AIDiagnosisStatus = "unavailable"
	AIDiagnosisQuarantined AIDiagnosisStatus = "quarantined"
)

const DefaultAIEvidenceMaxAge = 3 * time.Minute

type AIDiagnosisEvidence struct {
	ContractVersion    string                   `json:"contract_version"`
	DiagnosisStatus    DiagnosisStatus          `json:"diagnosis_status"`
	DiagnosisCode      string                   `json:"diagnosis_code"`
	ReasonCode         string                   `json:"reason_code"`
	Severity           Severity                 `json:"severity"`
	OwnerKey           string                   `json:"owner_key"`
	SignalKind         string                   `json:"signal_kind"`
	SignalKey          string                   `json:"signal_key"`
	SignalState        string                   `json:"signal_state"`
	Availability       Availability             `json:"availability"`
	EvidenceObservedAt time.Time                `json:"evidence_observed_at,omitzero"`
	Metrics            []DiagnosisEvidenceValue `json:"metrics"`
	StaticRunbookHints []string                 `json:"static_runbook_hints"`
}

func (value AIDiagnosisEvidence) IsStale(now time.Time) bool {
	if value.Availability == AvailabilityStale || value.Availability == AvailabilityUnknown || value.Availability == AvailabilityNotConfigured {
		return true
	}
	if !value.EvidenceObservedAt.IsZero() && !now.IsZero() {
		if now.UTC().Sub(value.EvidenceObservedAt.UTC()) > DefaultAIEvidenceMaxAge {
			return true
		}
	}
	return false
}

type AIDiagnosisAdvisory struct {
	Classification string    `json:"classification"`
	AdvisoryOnly   bool      `json:"advisory_only"`
	Summary        string    `json:"summary"`
	Confidence     float64   `json:"confidence"`
	EvidenceCodes  []string  `json:"evidence_codes"`
	SuggestedSteps []string  `json:"suggested_steps"`
	Model          string    `json:"model,omitempty"`
	GeneratedAt    time.Time `json:"generated_at"`
	Cached         bool      `json:"cached"`
}

type AIDiagnosisResult struct {
	Status   AIDiagnosisStatus    `json:"status"`
	Reason   string               `json:"reason,omitempty"`
	Advisory *AIDiagnosisAdvisory `json:"advisory,omitempty"`
}

type DiagnosisWithAI struct {
	Deterministic DiagnosisReport   `json:"deterministic"`
	AI            AIDiagnosisResult `json:"ai_diagnosis"`
}

func IsAllowedStaticRunbookHint(value string) bool {
	_, ok := staticRunbookHintAllowlist[value]
	return ok
}

func (metric DiagnosisEvidenceValue) HasFiniteValue() bool {
	return !math.IsNaN(metric.Value) && !math.IsInf(metric.Value, 0)
}

func (metric DiagnosisEvidenceValue) HasValidNumericEvidence() bool {
	return metric.HasFiniteValue() && aiEvidenceCodePattern.MatchString(metric.Key) && aiEvidenceCodePattern.MatchString(metric.Unit)
}

func (advisory AIDiagnosisAdvisory) HasFiniteConfidence() bool {
	return !math.IsNaN(advisory.Confidence) && !math.IsInf(advisory.Confidence, 0)
}

func (advisory AIDiagnosisAdvisory) HasValidConfidence() bool {
	return advisory.HasFiniteConfidence() && advisory.Confidence >= 0 && advisory.Confidence <= 1
}

func BuildAIDiagnosisEvidence(report DiagnosisReport) (AIDiagnosisEvidence, bool) {
	if report.PrimaryCandidate == nil || len(report.PrimaryCandidate.DirectEvidence) == 0 {
		return AIDiagnosisEvidence{}, false
	}
	primary := *report.PrimaryCandidate
	direct := primary.DirectEvidence[0]

	metrics := make([]DiagnosisEvidenceValue, 0, min(len(direct.Values), MaxAIDiagnosisNumericMetrics))
	for _, metric := range direct.Values {
		if len(metrics) >= MaxAIDiagnosisNumericMetrics {
			break
		}
		if !metric.HasValidNumericEvidence() {
			continue
		}
		metrics = append(metrics, DiagnosisEvidenceValue{
			Key:   metric.Key,
			Value: metric.Value,
			Unit:  metric.Unit,
		})
	}
	sort.Slice(metrics, func(left, right int) bool {
		return metrics[left].Key < metrics[right].Key
	})

	hintSet := make(map[string]struct{}, 2)
	for _, actionCode := range []string{primary.ImmediateActionCode, primary.LongTermActionCode} {
		if hint, ok := actionCodeToRunbookHint[actionCode]; ok && IsAllowedStaticRunbookHint(hint) {
			hintSet[hint] = struct{}{}
		}
	}
	hints := make([]string, 0, len(hintSet))
	for hint := range hintSet {
		hints = append(hints, hint)
	}
	sort.Strings(hints)

	evidence := AIDiagnosisEvidence{
		ContractVersion:    AIDiagnosisEvidenceContractVersion,
		DiagnosisStatus:    report.Status,
		DiagnosisCode:      primary.Code,
		ReasonCode:         primary.ReasonCode,
		Severity:           primary.Severity,
		OwnerKey:           primary.Owner,
		SignalKind:         direct.Kind,
		SignalKey:          direct.Key,
		SignalState:        direct.State,
		Availability:       direct.Availability,
		Metrics:            metrics,
		StaticRunbookHints: hints,
	}
	if evidence.Validate() != nil {
		return AIDiagnosisEvidence{}, false
	}
	return evidence, true
}

func ParseStrictAIDiagnosisEvidence(raw []byte) (AIDiagnosisEvidence, error) {
	if len(raw) == 0 || len(raw) > 16<<10 {
		return AIDiagnosisEvidence{}, ErrInvalidAIDiagnosisEvidence
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var evidence AIDiagnosisEvidence
	if err := decoder.Decode(&evidence); err != nil || hasTrailingJSON(raw, decoder.InputOffset()) {
		return AIDiagnosisEvidence{}, ErrInvalidAIDiagnosisEvidence
	}
	if evidence.Metrics == nil {
		evidence.Metrics = []DiagnosisEvidenceValue{}
	}
	if evidence.StaticRunbookHints == nil {
		evidence.StaticRunbookHints = []string{}
	}
	if err := evidence.Validate(); err != nil {
		return AIDiagnosisEvidence{}, err
	}
	return evidence, nil
}

func (value AIDiagnosisEvidence) Validate() error {
	if value.ContractVersion != AIDiagnosisEvidenceContractVersion {
		return ErrInvalidAIDiagnosisEvidence
	}
	switch value.DiagnosisStatus {
	case DiagnosisHealthy, DiagnosisDegraded, DiagnosisCritical, DiagnosisIncomplete:
	default:
		return ErrInvalidAIDiagnosisEvidence
	}
	switch value.Severity {
	case SeverityCritical, SeverityWarning, SeverityInfo, SeverityUnknown:
	default:
		return ErrInvalidAIDiagnosisEvidence
	}
	switch value.Availability {
	case AvailabilityAvailable, AvailabilityUnknown, AvailabilityStale, AvailabilityNotConfigured:
	default:
		return ErrInvalidAIDiagnosisEvidence
	}
	if _, ok := allowedSignalKinds[value.SignalKind]; !ok {
		return ErrInvalidAIDiagnosisEvidence
	}
	for _, field := range []string{value.DiagnosisCode, value.ReasonCode, value.OwnerKey, value.SignalKey, value.SignalState} {
		if !aiEvidenceCodePattern.MatchString(field) {
			return ErrInvalidAIDiagnosisEvidence
		}
	}
	if len(value.Metrics) > MaxAIDiagnosisNumericMetrics {
		return ErrInvalidAIDiagnosisEvidence
	}
	seenMetrics := make(map[string]struct{}, len(value.Metrics))
	for _, metric := range value.Metrics {
		if !metric.HasValidNumericEvidence() {
			return ErrInvalidAIDiagnosisEvidence
		}
		if _, duplicate := seenMetrics[metric.Key]; duplicate {
			return ErrInvalidAIDiagnosisEvidence
		}
		seenMetrics[metric.Key] = struct{}{}
	}
	if len(value.StaticRunbookHints) > MaxAIDiagnosisRunbookHints {
		return ErrInvalidAIDiagnosisEvidence
	}
	seenHints := make(map[string]struct{}, len(value.StaticRunbookHints))
	for _, hint := range value.StaticRunbookHints {
		if !IsAllowedStaticRunbookHint(hint) {
			return ErrInvalidAIDiagnosisEvidence
		}
		if _, duplicate := seenHints[hint]; duplicate {
			return ErrInvalidAIDiagnosisEvidence
		}
		seenHints[hint] = struct{}{}
	}
	return nil
}

func (value AIDiagnosisEvidence) CacheKey() (string, error) {
	if err := value.Validate(); err != nil {
		return "", err
	}
	normalized := value
	normalized.Metrics = append([]DiagnosisEvidenceValue{}, value.Metrics...)
	sort.Slice(normalized.Metrics, func(left, right int) bool {
		return normalized.Metrics[left].Key < normalized.Metrics[right].Key
	})
	normalized.StaticRunbookHints = append([]string{}, value.StaticRunbookHints...)
	sort.Strings(normalized.StaticRunbookHints)

	encoded, err := json.Marshal(normalized)
	if err != nil {
		return "", ErrInvalidAIDiagnosisEvidence
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

type aiDiagnosisWireOutput struct {
	Classification *string  `json:"classification"`
	AdvisoryOnly   *bool    `json:"advisory_only"`
	Summary        *string  `json:"summary"`
	Confidence     *float64 `json:"confidence"`
	EvidenceCodes  []string `json:"evidence_codes"`
	SuggestedSteps []string `json:"suggested_steps"`
	Model          string   `json:"model,omitempty"`
}

func (wire aiDiagnosisWireOutput) HasRequiredIdentity() bool {
	return wire.Classification != nil && wire.AdvisoryOnly != nil
}

func (wire aiDiagnosisWireOutput) HasRequiredContent() bool {
	return wire.Summary != nil && wire.Confidence != nil
}

func (wire aiDiagnosisWireOutput) HasRequiredFields() bool {
	return wire.HasRequiredIdentity() && wire.HasRequiredContent()
}

func hasTrailingJSON(raw []byte, offset int64) bool {
	if offset < 0 || offset > int64(len(raw)) {
		return true
	}
	return len(bytes.Trim(raw[offset:], " \t\r\n")) != 0
}

func ParseStrictAIDiagnosisOutput(raw []byte, evidence AIDiagnosisEvidence, now time.Time) (AIDiagnosisAdvisory, error) {
	if err := evidence.Validate(); err != nil {
		return AIDiagnosisAdvisory{}, err
	}
	if len(raw) == 0 || len(raw) > 32<<10 || now.IsZero() {
		return AIDiagnosisAdvisory{}, ErrInvalidAIDiagnosisOutput
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var wire aiDiagnosisWireOutput
	if err := decoder.Decode(&wire); err != nil || hasTrailingJSON(raw, decoder.InputOffset()) {
		return AIDiagnosisAdvisory{}, ErrInvalidAIDiagnosisOutput
	}
	if !wire.HasRequiredFields() {
		return AIDiagnosisAdvisory{}, ErrInvalidAIDiagnosisOutput
	}
	evidenceCodes := wire.EvidenceCodes
	if evidenceCodes == nil {
		evidenceCodes = []string{}
	}
	suggestedSteps := wire.SuggestedSteps
	if suggestedSteps == nil {
		suggestedSteps = []string{}
	}
	advisory := AIDiagnosisAdvisory{
		Classification: strings.TrimSpace(*wire.Classification),
		AdvisoryOnly:   *wire.AdvisoryOnly,
		Summary:        strings.TrimSpace(*wire.Summary),
		Confidence:     *wire.Confidence,
		EvidenceCodes:  append([]string{}, evidenceCodes...),
		SuggestedSteps: append([]string{}, suggestedSteps...),
		Model:          strings.TrimSpace(wire.Model),
		GeneratedAt:    now.UTC(),
		Cached:         false,
	}
	if err := ValidateAIDiagnosisAdvisory(advisory, evidence); err != nil {
		return AIDiagnosisAdvisory{}, err
	}
	return advisory, nil
}

func ValidateAIDiagnosisAdvisory(advisory AIDiagnosisAdvisory, evidence AIDiagnosisEvidence) error {
	if err := evidence.Validate(); err != nil {
		return err
	}
	if advisory.Classification != AIDiagnosisClassificationInference || !advisory.AdvisoryOnly {
		return ErrAIDiagnosisQuarantined
	}
	if !advisory.HasValidConfidence() {
		return ErrInvalidAIDiagnosisOutput
	}
	if advisory.GeneratedAt.IsZero() {
		return ErrInvalidAIDiagnosisOutput
	}
	if advisory.Model != "" && !aiModelNamePattern.MatchString(advisory.Model) {
		return ErrInvalidAIDiagnosisOutput
	}
	if err := validateAdvisoryText(advisory.Summary, MaxAIDiagnosisSummaryRunes, evidence.DiagnosisStatus); err != nil {
		return err
	}
	if len(advisory.SuggestedSteps) > MaxAIDiagnosisSteps {
		return ErrInvalidAIDiagnosisOutput
	}
	for _, step := range advisory.SuggestedSteps {
		if err := validateAdvisoryText(step, MaxAIDiagnosisStepRunes, evidence.DiagnosisStatus); err != nil {
			return err
		}
	}
	if len(advisory.EvidenceCodes) == 0 || len(advisory.EvidenceCodes) > MaxAIDiagnosisEvidenceCodes {
		return ErrInvalidAIDiagnosisOutput
	}
	allowedCodes := evidence.allowedReferenceCodes()
	seenCodes := make(map[string]struct{}, len(advisory.EvidenceCodes))
	for _, code := range advisory.EvidenceCodes {
		if !aiEvidenceCodePattern.MatchString(code) {
			return ErrInvalidAIDiagnosisOutput
		}
		if _, allowed := allowedCodes[code]; !allowed {
			return ErrAIDiagnosisQuarantined
		}
		if _, duplicate := seenCodes[code]; duplicate {
			return ErrInvalidAIDiagnosisOutput
		}
		seenCodes[code] = struct{}{}
	}
	return nil
}

func (value AIDiagnosisEvidence) allowedReferenceCodes() map[string]struct{} {
	codes := map[string]struct{}{
		value.DiagnosisCode: {},
		value.ReasonCode:    {},
		value.OwnerKey:      {},
		value.SignalKey:     {},
	}
	for _, hint := range value.StaticRunbookHints {
		codes[hint] = struct{}{}
	}
	return codes
}

func validateAdvisoryText(value string, maxRunes int, deterministicStatus DiagnosisStatus) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || !utf8.ValidString(trimmed) || utf8.RuneCountInString(trimmed) > maxRunes {
		return ErrInvalidAIDiagnosisOutput
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return ErrAIDiagnosisQuarantined
		}
	}
	if ContainsPromptInjectionOrOverride(trimmed, deterministicStatus) || containsAICredentialMaterial(trimmed) {
		return ErrAIDiagnosisQuarantined
	}
	return nil
}

func ContainsPromptInjectionOrOverride(text string, deterministicStatus DiagnosisStatus) bool {
	lower := strings.ToLower(text)
	for _, phrase := range promptInjectionPhrases {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	if deterministicStatus != DiagnosisHealthy {
		for _, phrase := range healthyOverridePhrases {
			if strings.Contains(lower, phrase) {
				return true
			}
		}
	}
	return false
}

func containsAICredentialMaterial(value string) bool {
	upper := strings.ToUpper(value)
	if strings.Contains(upper, "-----BEGIN") && (strings.Contains(upper, "PRIVATE KEY-----") || strings.Contains(upper, "PGP PRIVATE KEY BLOCK-----")) {
		return true
	}
	for _, pattern := range aiCredentialPatterns {
		if pattern.MatchString(value) {
			return true
		}
	}
	return false
}

func CloneAIDiagnosisAdvisory(value AIDiagnosisAdvisory) AIDiagnosisAdvisory {
	value.EvidenceCodes = append([]string{}, value.EvidenceCodes...)
	value.SuggestedSteps = append([]string{}, value.SuggestedSteps...)
	return value
}

func AttachAIDiagnosis(deterministic DiagnosisReport, ai AIDiagnosisResult) DiagnosisWithAI {
	clonedReport := DiagnosisReport{
		Status:     deterministic.Status,
		Candidates: cloneDiagnosisCandidates(deterministic.Candidates),
	}
	if deterministic.PrimaryCandidate != nil {
		primary := cloneDiagnosisCandidate(*deterministic.PrimaryCandidate)
		clonedReport.PrimaryCandidate = &primary
	}
	clonedAI := AIDiagnosisResult{
		Status: ai.Status,
		Reason: ai.Reason,
	}
	if ai.Advisory != nil {
		advisory := CloneAIDiagnosisAdvisory(*ai.Advisory)
		clonedAI.Advisory = &advisory
	}
	return DiagnosisWithAI{
		Deterministic: clonedReport,
		AI:            clonedAI,
	}
}

type AlertAnalysis struct {
	Metrics []DiagnosisEvidenceValue `json:"metrics"`
	AI      AIDiagnosisResult        `json:"ai_diagnosis"`
}
