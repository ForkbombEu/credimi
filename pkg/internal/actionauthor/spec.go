// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"cmp"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/forkbombeu/credimi/pkg/internal/canonify"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"gopkg.in/yaml.v3"
)

// PrereqRule says whether a slot's action starts from prerequisite actions.
type PrereqRule int

// Prerequisite rules of the slots.
const (
	PrereqForbidden PrereqRule = iota
	PrereqRequired
	PrereqOptional
)

// SlotRule describes one action category the agent can author.
type SlotRule struct {
	Category      string
	Prerequisites PrereqRule
	Rejection     bool
	Wait          bool
}

// SlotInstallApp is the slot, and category, of the action installing a store wallet.
const SlotInstallApp = "install-app"

// Slots lists the action categories the agent can author.
// install-app: the agent installs a store wallet; only for wallets selected
// from the Play Store, so Android only.
var Slots = map[string]SlotRule{
	"onboarding":   {Category: "onboarding", Prerequisites: PrereqForbidden},
	SlotInstallApp: {Category: SlotInstallApp, Prerequisites: PrereqForbidden},
	"get-credential": {
		Category:      "get-credential-generic",
		Prerequisites: PrereqRequired,
		Rejection:     true,
	},
	"get-credential-specific": {
		Category:      "get-credential-specific",
		Prerequisites: PrereqRequired,
		Rejection:     true,
	},
	"verify-credential": {
		Category:      "verify-credential",
		Prerequisites: PrereqRequired,
		Rejection:     true,
	},
	"other": {
		Category:      "other",
		Prerequisites: PrereqOptional,
		Rejection:     true,
		Wait:          true,
	},
}

// Outcomes of an authored action.
const (
	OutcomeSuccess   = "success"
	OutcomeRejection = "rejection"
	OutcomeWait      = "wait"
	// OutcomeTolerant is only for FCAF roles: the step never fails on the
	// outcome, the protocol evidence decides.
	OutcomeTolerant = "tolerant"
)

// MaxWaitSeconds bounds the wait of a wait action.
const MaxWaitSeconds = 600

// Parameter source kinds.
const (
	SourceCredentialOffer     = "credential_offer"
	SourceUseCaseVerification = "use_case_verification"
	SourceHTTP                = "http"
	SourceLiteral             = "literal"
)

const (
	maxPrerequisites   = 5
	maxParameters      = 8
	maxLiteralLength   = 1000
	maxHTTPBodyBytes   = 16 * 1024
	httpsScheme        = "https://"
	allowedHeadersRule = "only Content-Type, Accept and Accept-Language are allowed; " +
		"credentials must not be stored in Temporal history"
	parameterNameRule  = "^[A-Za-z][A-Za-z0-9_]{0,63}$"
	actionParameterRef = `\$\{([A-Za-z][A-Za-z0-9_]{0,63})\}`
	candidateKeyRule   = "^a[1-9][0-9]{0,2}$"
)

var (
	parameterName   = regexp.MustCompile(parameterNameRule)
	actionParameter = regexp.MustCompile(actionParameterRef)
	// candidateKey is the key the runner gives each action a session writes.
	candidateKey    = regexp.MustCompile(candidateKeyRule)
	fcafRoleName    = regexp.MustCompile(`^[a-z0-9-]+$`)
	statusReference = regexp.MustCompile(`\$\{([^}]*)\}`)
	// allowedHeaders are the http source request headers, lower case: the
	// session input is stored in Temporal history, so no header may carry a
	// credential.
	allowedHeaders = map[string]bool{
		"content-type":    true,
		"accept":          true,
		"accept-language": true,
	}
)

// Spec describes the action a session authors: its slot, expected outcome,
// starting state and runtime parameters. A wait action keeps the device idle
// for WaitSeconds: its code ends with extendedWaitUntil on a visible
// condition, optional: true and timeout: WaitSeconds * 1000 (see ValidateCode).
type Spec struct {
	Slot          string             `json:"slot"`
	Outcome       string             `json:"outcome,omitempty"` // "success" (default) | "rejection" | "wait" | "tolerant"
	WaitSeconds   int                `json:"wait_seconds,omitempty"`
	Prerequisites []PrerequisiteSpec `json:"prerequisites,omitempty"`
	Parameters    []ParameterSpec    `json:"parameters,omitempty"`
	// Replaces names the caller's own action this plan rewrites in place.
	Replaces *ReplaceSpec `json:"replaces,omitempty"`
	// FCAFRole binds the plan to a role of the FCAF wallet role contract.
	FCAFRole string `json:"fcaf_role,omitempty"`
}

// ReplaceSpec is the existing action a plan rewrites in place, and the hash
// of its code when the plan was checked: the approval binds both.
type ReplaceSpec struct {
	Action     string `json:"action"`                // canonified org/wallet/action path
	CodeSHA256 string `json:"code_sha256,omitempty"` // CodeSHA256 of the action's code when the plan was checked
}

// ReplaceTarget is the action a checked plan replaces, with its current code.
type ReplaceTarget struct {
	Action   string `json:"action"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Code     string `json:"code"`
}

// PrerequisiteSpec is a stored action that builds the starting state, with
// values for its own parameters, or an unsaved action of the same session,
// by candidate key: its values come from that candidate's own plan. Save
// resolves a candidate to its saved record's path and keeps the key.
type PrerequisiteSpec struct {
	Action     string          `json:"action,omitempty"`    // canonified wallet action path org/wallet/action
	Candidate  string          `json:"candidate,omitempty"` // candidate key a<number> of the session
	Parameters []ParameterSpec `json:"parameters,omitempty"`
}

// ParameterSpec names a runtime parameter and the source of its fresh values.
type ParameterSpec struct {
	Name   string     `json:"name"`
	Source SourceSpec `json:"source"`
}

// SourceSpec generates a parameter value: a Credimi credential offer, a
// use-case verification, a declared HTTP call or a fixed value.
type SourceSpec struct {
	Kind       string             `json:"kind"` // credential_offer | use_case_verification | http | literal
	Identifier string             `json:"identifier,omitempty"`
	Value      string             `json:"value,omitempty"`
	Request    *HTTPSourceRequest `json:"request,omitempty"`
	ValuePath  string             `json:"value_path,omitempty"`
	Captures   map[string]string  `json:"captures,omitempty"`
	Status     *StatusSpec        `json:"status,omitempty"`
}

// HTTPSourceRequest is the HTTP call of an http source.
type HTTPSourceRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    any               `json:"body,omitempty"`
}

// StatusSpec is the protocol session status an http source's issuer or
// verifier must reach after the action ran.
type StatusSpec struct {
	URL       string   `json:"url"` // may contain ${capture}
	Path      string   `json:"path"`
	Success   []string `json:"success,omitempty"`
	Rejection []string `json:"rejection,omitempty"`
}

// PlanSHA256 hashes the JSON encoding of a normalized spec.
func PlanSHA256(s Spec) string {
	encoded, err := json.Marshal(s)
	if err != nil {
		// A Spec holds only JSON-encodable values; http bodies come from JSON.
		panic(fmt.Sprintf("encode plan: %v", err))
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

// ParameterInfo describes a runtime parameter of the authored action; its
// values are generated by Credimi, never shown to the agent.
type ParameterInfo struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
	HasStatus   bool   `json:"has_status"`
}

// ParameterDescription tells the agent what a parameter's values are,
// without revealing them.
func ParameterDescription(src SourceSpec) string {
	switch src.Kind {
	case SourceCredentialOffer:
		return "credential offer deeplink of " + src.Identifier
	case SourceUseCaseVerification:
		return "presentation request deeplink of " + src.Identifier
	case SourceHTTP:
		if src.Request == nil {
			return src.ValuePath
		}
		return src.Request.Method + " " + src.Request.URL + " → " + src.ValuePath
	default:
		return "fixed value"
	}
}

// ParameterInfos describes the spec's own parameters, in order.
func ParameterInfos(s Spec) []ParameterInfo {
	infos := make([]ParameterInfo, 0, len(s.Parameters))
	for _, parameter := range s.Parameters {
		infos = append(infos, ParameterInfo{
			Name:        parameter.Name,
			Kind:        parameter.Source.Kind,
			Description: ParameterDescription(parameter.Source),
			HasStatus:   parameter.Source.Status != nil,
		})
	}
	return infos
}

// ResolvedPrerequisite is a prerequisite action the agent runs before
// exploring and before every replay. An unsaved candidate of the session has
// only its Candidate key: the agent runs that candidate's own code.
type ResolvedPrerequisite struct {
	Action     string   `json:"action"`
	Candidate  string   `json:"candidate,omitempty"`
	Name       string   `json:"name"`
	Code       string   `json:"code"`
	Parameters []string `json:"parameters"`
}

// ResolvePrerequisites checks the spec's records like CheckSpecRecords,
// requires each saved prerequisite's own starting actions before it, in the
// same order (see resolvePrerequisiteRecords), and returns its prerequisite
// actions in order, with their code; an unsaved candidate has no code yet.
func ResolvePrerequisites(
	app core.App,
	selection Selection,
	spec *Spec,
) ([]ResolvedPrerequisite, error) {
	records, err := resolvePrerequisiteRecords(app, selection, spec)
	if err != nil {
		return nil, err
	}
	resolved := make([]ResolvedPrerequisite, 0, len(records))
	for i, record := range records {
		prerequisite := spec.Prerequisites[i]
		if record == nil {
			resolved = append(resolved, ResolvedPrerequisite{
				Candidate:  prerequisite.Candidate,
				Parameters: []string{},
			})
			continue
		}
		resolved = append(resolved, ResolvedPrerequisite{
			Action:     prerequisite.Action,
			Candidate:  prerequisite.Candidate,
			Name:       record.GetString("name"),
			Code:       record.GetString("code"),
			Parameters: ActionParameters(record.GetString("code")),
		})
	}
	return resolved, nil
}

// resolvePrerequisiteRecords checks the spec's records like CheckSpecRecords
// and requires each saved prerequisite's own starting actions (its recorded
// starts) among the prerequisites listed before it, in the same order,
// matched by record (savedStart.matches), so renaming the wallet or a
// starting action keeps the chain. It returns the prerequisite records in
// order, nil for an unsaved candidate. Only direct chains are checked: each
// prerequisite's own chain was checked when it was saved. A prerequisite
// whose provenance has no ID for each starting action has unknown starts and
// is refused.
func resolvePrerequisiteRecords(
	app core.App,
	selection Selection,
	spec *Spec,
) ([]*core.Record, error) {
	records, err := CheckSpecRecords(app, selection, spec)
	if err != nil {
		return nil, err
	}
	paths := make([]string, len(records))
	for i, record := range records {
		if record == nil {
			continue
		}
		if paths[i], err = walletActionPath(app, record); err != nil {
			return nil, err
		}
	}
	for i, record := range records {
		if record == nil {
			continue
		}
		starts, known := savedStarts(savedProvenance(record))
		if !known {
			return nil, invalidf(
				"prerequisite %s was saved without the IDs of its starting actions: write it again",
				spec.Prerequisites[i].Action,
			)
		}
		starts, err := liveStarts(app, starts)
		if err != nil {
			return nil, err
		}
		missing, ok := missingInOrder(starts, records[:i], savedStart.matches)
		if !ok {
			continue
		}
		start, err := missingStartPath(
			app,
			selection.Organization.Id,
			record.GetString("owner"),
			missing,
			records,
			paths,
		)
		if err != nil {
			return nil, err
		}
		return nil, &MissingStartError{Action: spec.Prerequisites[i].Action, Start: start}
	}
	return records, nil
}

// missingInOrder returns the first of starts that the earlier prerequisites
// don't list in the same relative order, as matches compares a start with
// one; ok is false when none is missing.
func missingInOrder[S, E any](
	starts []S,
	earlier []E,
	matches func(S, E) bool,
) (missing S, ok bool) {
	next := 0
	for _, start := range starts {
		for next < len(earlier) && !matches(start, earlier[next]) {
			next++
		}
		if next == len(earlier) {
			return start, true
		}
		next++
	}
	return missing, false
}

// CheckCandidateStarts checks the spec's candidate prerequisites against the
// session's candidates (their prerequisite refs by key: a stored action's
// path or a candidate's key, in order): each must be a candidate other than
// key (the candidate the spec describes, "" for a new one), must not start
// from key, directly or through other candidates, and must be listed after
// the actions it starts from, in the same order. It wraps ErrInvalid.
func CheckCandidateStarts(spec *Spec, key string, candidates map[string][]string) error {
	refs := make([]string, len(spec.Prerequisites))
	for i, prerequisite := range spec.Prerequisites {
		refs[i] = cmp.Or(prerequisite.Action, prerequisite.Candidate)
	}
	for i, prerequisite := range spec.Prerequisites {
		ref := prerequisite.Candidate
		if ref == "" {
			continue
		}
		starts, ok := candidates[ref]
		switch {
		case !ok || ref == key:
			return invalidf("prerequisite %s is not an action of this session", ref)
		case key != "" && startsFrom(candidates, ref, key):
			return invalidf("prerequisite %s starts from this action", ref)
		}
		if missing, ok := missingInOrder(starts, refs[:i], equalRefs); ok {
			return invalidf("prerequisite %s starts from %s: list it before %s", ref, missing, ref)
		}
	}
	return nil
}

func equalRefs(start, earlier string) bool { return start == earlier }

// startsFrom reports whether the candidate ref starts from the candidate
// key, directly or through other candidates. The refs come from the agent,
// so a cycle among them ends the walk too.
func startsFrom(candidates map[string][]string, ref, key string) bool {
	visited := map[string]bool{ref: true}
	pending := []string{ref}
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, start := range candidates[current] {
			if start == key {
				return true
			}
			if !visited[start] {
				visited[start] = true
				pending = append(pending, start)
			}
		}
	}
	return false
}

// missingStartPath names a missing starting action by its current path, as
// the caller organization orgID may see it: the path of the record its ID
// resolves to (savedStartPath), or of the spec's record (whose current
// paths are paths) its stored path matches, else storedStartPath.
// holderOwner owns the prerequisite whose provenance holds the start.
func missingStartPath(
	app core.App,
	orgID, holderOwner string,
	start savedStart,
	records []*core.Record,
	paths []string,
) (string, error) {
	if start.ID != "" {
		return savedStartPath(app, orgID, holderOwner, start)
	}
	for i, record := range records {
		if start.matches(record) {
			return paths[i], nil
		}
	}
	return storedStartPath(app, orgID, holderOwner, start.Path)
}

// MissingStartError refuses a prerequisite (Action) listed before a stored
// action it starts from (Start); it wraps ErrInvalid.
type MissingStartError struct {
	Action string
	Start  string
}

func (e *MissingStartError) Error() string {
	return fmt.Sprintf("%s: prerequisite %s starts from %s: list it before %s",
		ErrInvalid, e.Action, e.Start, e.Action)
}

func (e *MissingStartError) Unwrap() error { return ErrInvalid }

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

// SlotCategory returns the wallet_actions category of a slot.
func SlotCategory(slot string) string {
	return Slots[slot].Category
}

func slotNames() string {
	names := make([]string, 0, len(Slots))
	for name := range Slots {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// Normalize sets the default outcome and validates the spec.
func (s *Spec) Normalize() error {
	if s.Outcome == "" {
		s.Outcome = OutcomeSuccess
	}
	rule, ok := Slots[s.Slot]
	if !ok {
		return invalidf("slot: must be one of %s", slotNames())
	}
	s.FCAFRole = strings.TrimSpace(s.FCAFRole)
	if s.FCAFRole != "" && !fcafRoleName.MatchString(s.FCAFRole) {
		return invalidf("fcaf_role: must be an FCAF role name")
	}
	switch s.Outcome {
	case OutcomeSuccess:
	case OutcomeRejection:
		if !rule.Rejection {
			return invalidf("outcome: the %s slot has no rejection outcome", s.Slot)
		}
	case OutcomeWait:
		if !rule.Wait {
			return invalidf("outcome: the %s slot has no wait outcome", s.Slot)
		}
	case OutcomeTolerant:
		if s.FCAFRole == "" {
			return invalidf("outcome: tolerant is only for FCAF roles")
		}
	default:
		return invalidf("outcome: must be success, rejection, wait or tolerant")
	}
	if s.Outcome == OutcomeWait {
		if s.WaitSeconds < 1 || s.WaitSeconds > MaxWaitSeconds {
			return invalidf("wait_seconds: must be 1-%d for the wait outcome", MaxWaitSeconds)
		}
		if len(s.Parameters) > 0 {
			return invalidf("parameters: a wait action takes no parameters")
		}
	} else if s.WaitSeconds != 0 {
		return invalidf("wait_seconds: only the wait outcome takes a wait")
	}
	switch {
	case rule.Prerequisites == PrereqForbidden && len(s.Prerequisites) > 0:
		return invalidf("prerequisites: the %s slot takes no prerequisites", s.Slot)
	case rule.Prerequisites == PrereqRequired && len(s.Prerequisites) == 0:
		return invalidf("prerequisites: the %s slot needs at least one prerequisite", s.Slot)
	case len(s.Prerequisites) > maxPrerequisites:
		return invalidf("prerequisites: at most %d", maxPrerequisites)
	}
	candidates := make(map[string]bool, len(s.Prerequisites))
	for i := range s.Prerequisites {
		field := fmt.Sprintf("prerequisites[%d]", i)
		prerequisite := &s.Prerequisites[i]
		if prerequisite.Candidate != "" {
			if err := checkCandidatePrerequisite(field, *prerequisite, candidates); err != nil {
				return err
			}
			continue
		}
		prerequisite.Action = canonify.NormalizePath(prerequisite.Action)
		if prerequisite.Action == "" {
			return invalidf("%s.action: required", field)
		}
		if err := validateParameters(field+".parameters", prerequisite.Parameters, ""); err != nil {
			return err
		}
	}
	if s.Replaces != nil {
		s.Replaces.Action = canonify.NormalizePath(s.Replaces.Action)
		if s.Replaces.Action == "" {
			return invalidf("replaces.action is required")
		}
	}
	return validateParameters("parameters", s.Parameters, s.Outcome)
}

// checkCandidatePrerequisite validates a prerequisite naming an unsaved
// action of the session; seen collects the keys of the earlier ones.
func checkCandidatePrerequisite(
	field string,
	prerequisite PrerequisiteSpec,
	seen map[string]bool,
) error {
	key := prerequisite.Candidate
	switch {
	case !candidateKey.MatchString(key):
		return invalidf("%s.candidate: must match a<number>", field)
	case prerequisite.Action != "":
		return invalidf("%s: give action or candidate, not both", field)
	case len(prerequisite.Parameters) > 0:
		return invalidf("%s.parameters: a candidate's parameters come from its own plan", field)
	case seen[key]:
		return invalidf("%s.candidate: duplicate %s", field, key)
	}
	seen[key] = true
	return nil
}

// IsCandidateKey reports whether key is a candidate key (a<number>).
func IsCandidateKey(key string) bool {
	return candidateKey.MatchString(key)
}

// validateParameters checks one parameter list; outcome is empty for
// prerequisite lists, which cannot check a protocol status.
func validateParameters(field string, parameters []ParameterSpec, outcome string) error {
	if len(parameters) > maxParameters {
		return invalidf("%s: at most %d", field, maxParameters)
	}
	seen := make(map[string]bool, len(parameters))
	for i, parameter := range parameters {
		item := fmt.Sprintf("%s[%d]", field, i)
		if !parameterName.MatchString(parameter.Name) {
			return invalidf("%s.name: must match %s", item, parameterNameRule)
		}
		if seen[parameter.Name] {
			return invalidf("%s.name: duplicate name %s", item, parameter.Name)
		}
		seen[parameter.Name] = true
		if err := validateSource(item+".source", parameter.Source, outcome); err != nil {
			return err
		}
	}
	return nil
}

func validateSource(field string, source SourceSpec, outcome string) error {
	switch source.Kind {
	case SourceCredentialOffer, SourceUseCaseVerification:
		if source.Identifier == "" {
			return invalidf("%s.identifier: required", field)
		}
		if source.Value != "" || source.Request != nil || source.ValuePath != "" ||
			len(source.Captures) > 0 || source.Status != nil {
			return invalidf("%s: kind %s takes only an identifier", field, source.Kind)
		}
		return nil
	case SourceLiteral:
		if n := utf8.RuneCountInString(source.Value); n < 1 || n > maxLiteralLength {
			return invalidf("%s.value: must be 1-%d characters", field, maxLiteralLength)
		}
		return nil
	case SourceHTTP:
		return validateHTTPSource(field, source, outcome)
	default:
		return invalidf(
			"%s.kind: must be credential_offer, use_case_verification, http or literal",
			field,
		)
	}
}

func validateHTTPSource(field string, source SourceSpec, outcome string) error {
	request := source.Request
	if request == nil {
		return invalidf("%s.request: required", field)
	}
	if request.Method != "GET" && request.Method != "POST" {
		return invalidf("%s.request.method: must be GET or POST", field)
	}
	if !isHTTPSURL(request.URL) {
		return invalidf("%s.request.url: must be an https URL", field)
	}
	for name := range request.Headers {
		if !allowedHeaders[strings.ToLower(name)] {
			return invalidf("%s.request.headers: %s", field, allowedHeadersRule)
		}
	}
	if request.Body != nil {
		body, err := json.Marshal(request.Body)
		if err != nil {
			return invalidf("%s.request.body: must be JSON", field)
		}
		if len(body) > maxHTTPBodyBytes {
			return invalidf("%s.request.body: must be at most 16 KiB", field)
		}
	}
	if source.ValuePath == "" {
		return invalidf("%s.value_path: required", field)
	}
	for name, path := range source.Captures {
		if !parameterName.MatchString(name) {
			return invalidf("%s.captures.%s: name must match %s", field, name, parameterNameRule)
		}
		if path == "" {
			return invalidf("%s.captures.%s: path required", field, name)
		}
	}
	if source.Status == nil {
		return nil
	}
	return validateStatus(field+".status", source, outcome)
}

func validateStatus(field string, source SourceSpec, outcome string) error {
	status := source.Status
	if outcome == "" {
		return invalidf("%s: only the new action's parameters can check a protocol status", field)
	}
	host, err := StatusTemplateHost(status.URL)
	if err != nil {
		return invalidf("%s.url: %v", field, err)
	}
	if strings.Contains(host, statusPlaceholder) {
		return invalidf("%s.url: the host must not use captures", field)
	}
	for _, match := range statusReference.FindAllStringSubmatch(status.URL, -1) {
		if _, ok := source.Captures[match[1]]; !ok {
			return invalidf("%s.url: ${%s} is not a capture", field, match[1])
		}
	}
	if status.Path == "" {
		return invalidf("%s.path: required", field)
	}
	if outcome == OutcomeSuccess && len(status.Success) == 0 {
		return invalidf("%s.success: required for a success outcome", field)
	}
	if outcome == OutcomeRejection && len(status.Rejection) == 0 {
		return invalidf("%s.rejection: required for a rejection outcome", field)
	}
	return nil
}

// statusPlaceholder stands for a ${capture} while a status URL template is parsed.
const statusPlaceholder = "credimi-capture"

// StatusTemplateHost returns the host of a status URL template, its
// ${capture} references replaced by a placeholder. Validation refuses a host
// that contains the placeholder, so the check activity can require the
// filled URL to keep exactly this host.
func StatusTemplateHost(template string) (string, error) {
	parsed, err := url.Parse(statusReference.ReplaceAllString(template, statusPlaceholder))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", errors.New("must be an https URL")
	}
	return parsed.Host, nil
}

func isHTTPSURL(raw string) bool {
	if !strings.HasPrefix(raw, httpsScheme) {
		return false
	}
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Host != ""
}

// LookupPath reads a dot-separated path in decoded JSON; numeric segments
// index arrays. It returns strings and numbers only.
func LookupPath(v any, path string) (string, bool) {
	if path == "" {
		return "", false
	}
	current := v
	for _, segment := range strings.Split(path, ".") {
		switch node := current.(type) {
		case map[string]any:
			next, ok := node[segment]
			if !ok {
				return "", false
			}
			current = next
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(node) {
				return "", false
			}
			current = node[index]
		default:
			return "", false
		}
	}
	switch value := current.(type) {
	case string:
		return value, true
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64), true
	case json.Number:
		return value.String(), true
	default:
		return "", false
	}
}

// ActionParameters returns the sorted unique bare ${name} references of an
// action YAML, minus the keys of its header env map and DevicePINVariable,
// which the runner sets and nobody passes.
func ActionParameters(code string) []string {
	var header struct {
		Env map[string]any `yaml:"env"`
	}
	_ = yaml.NewDecoder(strings.NewReader(code)).Decode(&header)
	seen := map[string]bool{}
	names := []string{}
	for _, match := range actionParameter.FindAllStringSubmatch(code, -1) {
		name := match[1]
		if _, local := header.Env[name]; local || seen[name] || name == DevicePINVariable {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// CheckRecordAccess resolves a canonified path to a record of the collection
// that is published or owned by the organization.
func CheckRecordAccess(app core.App, collection, path, orgID string) (*core.Record, error) {
	record, err := resolveCollectionPath(app, collection, canonify.NormalizePath(path))
	if errors.Is(err, sql.ErrNoRows) ||
		(err == nil && !record.GetBool("published") && record.GetString("owner") != orgID) {
		return nil, invalidf("%s not found", path)
	}
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", path, err)
	}
	return record, nil
}

// resolveCollectionPath walks the canonified path of one collection only:
// canonify.Resolve picks any collection with that path length.
func resolveCollectionPath(app core.App, collection, path string) (*core.Record, error) {
	var chain []string
	for current := collection; ; {
		tpl, ok := canonify.CanonifyPaths[current]
		if !ok {
			return nil, sql.ErrNoRows
		}
		chain = append([]string{current}, chain...)
		if tpl.Parent == nil {
			break
		}
		current = tpl.Parent.Collection
	}
	segments := strings.Split(path, "/")
	if len(segments) != len(chain) {
		return nil, sql.ErrNoRows
	}
	var record *core.Record
	for i, name := range chain {
		tpl := canonify.CanonifyPaths[name]
		filter := dbx.HashExp{tpl.CanonifiedField: segments[i]}
		if i > 0 {
			filter[tpl.Parent.Field] = record.Id
		}
		records, err := app.FindAllRecords(name, filter)
		if err != nil {
			return nil, err
		}
		if len(records) != 1 || segments[i] == "" {
			return nil, sql.ErrNoRows
		}
		record = records[0]
	}
	return record, nil
}

// checkStoreSlot refuses the install-app slot for a wallet version: only a
// wallet selected from the store is installed by its action.
func checkStoreSlot(slot string, selection Selection) error {
	if slot == SlotInstallApp && selection.Source != SourceStore {
		return invalidf("the install-app slot needs a wallet selected from the store")
	}
	return nil
}

// CheckSpecRecords checks that every record the spec names is accessible to
// the selected organization, and returns the prerequisite actions in order,
// nil for an unsaved candidate. Prerequisites must be actions of the
// selected wallet and receive exactly the parameters their code references;
// a resolved candidate's parameters were checked against its own plan when
// it was saved.
func CheckSpecRecords(app core.App, selection Selection, spec *Spec) ([]*core.Record, error) {
	if err := checkStoreSlot(spec.Slot, selection); err != nil {
		return nil, err
	}
	orgID := selection.Organization.Id
	prerequisites := make([]*core.Record, 0, len(spec.Prerequisites))
	for _, prerequisite := range spec.Prerequisites {
		if prerequisite.Candidate != "" && prerequisite.Action == "" {
			prerequisites = append(prerequisites, nil)
			continue
		}
		record, err := CheckRecordAccess(app, "wallet_actions", prerequisite.Action, orgID)
		if err != nil {
			return nil, err
		}
		if record.GetString("wallet") != selection.Wallet.Id {
			return nil, invalidf("prerequisite %s belongs to another wallet", prerequisite.Action)
		}
		if prerequisite.Candidate == "" {
			if err := checkPrerequisiteParameters(record, prerequisite); err != nil {
				return nil, err
			}
		}
		if err := checkSourceRecords(app, prerequisite.Parameters, orgID); err != nil {
			return nil, err
		}
		prerequisites = append(prerequisites, record)
	}
	if err := checkSourceRecords(app, spec.Parameters, orgID); err != nil {
		return nil, err
	}
	return prerequisites, nil
}

// checkPrerequisiteParameters requires a saved prerequisite to receive
// exactly the parameters its code references.
func checkPrerequisiteParameters(record *core.Record, prerequisite PrerequisiteSpec) error {
	needed := ActionParameters(record.GetString("code"))
	given := ParameterNames(prerequisite.Parameters)
	sort.Strings(given)
	if strings.Join(needed, "\x00") != strings.Join(given, "\x00") {
		return invalidf(
			"prerequisite %s needs parameters %v, got %v",
			prerequisite.Action,
			needed,
			given,
		)
	}
	return nil
}

// CheckReplaceTarget checks the action the spec replaces, if any, and returns
// its record; nil without Replaces. The target must be an action of the
// selected wallet owned by the selected organization (a published action of
// another organization is refused), of the slot's category and not one of
// the spec's prerequisites. An empty CodeSHA256 is filled with the hash of
// the target's current code; another hash must still match it, unless the
// record holds exactly what a save replacing that hash wrote, so Save can
// recognize its own retry.
func CheckReplaceTarget(app core.App, selection Selection, spec *Spec) (*core.Record, error) {
	if spec.Replaces == nil {
		return nil, nil
	}
	record, err := replaceTarget(app, selection, spec)
	if err != nil {
		return nil, err
	}
	current := CodeSHA256(record.GetString("code"))
	switch spec.Replaces.CodeSHA256 {
	case "":
		spec.Replaces.CodeSHA256 = current
	case current:
	default:
		if !replacedFrom(record, spec.Replaces.CodeSHA256) {
			return nil, invalidf(
				"replaces: %s changed since the plan was checked; describe the action again",
				spec.Replaces.Action,
			)
		}
	}
	return record, nil
}

// replaceTarget resolves the spec's replaced action and checks its owner,
// wallet and category, and that it is not a prerequisite. It does not check
// the code hash.
func replaceTarget(app core.App, selection Selection, spec *Spec) (*core.Record, error) {
	action := spec.Replaces.Action
	record, err := resolveCollectionPath(app, "wallet_actions", action)
	if errors.Is(err, sql.ErrNoRows) || (err == nil &&
		(record.GetString("owner") != selection.Organization.Id ||
			record.GetString("wallet") != selection.Wallet.Id)) {
		return nil, invalidf("replaces: %s is not an action of this wallet you can edit", action)
	}
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", action, err)
	}
	if category := record.GetString("category"); category != SlotCategory(spec.Slot) {
		return nil, invalidf(
			"replaces: %s is a %s action; describe it with the slot of that category",
			action,
			category,
		)
	}
	for _, prerequisite := range spec.Prerequisites {
		if prerequisite.Action == action {
			return nil, invalidf("replaces: %s cannot also be a starting action", action)
		}
	}
	return record, nil
}

// replacedFrom reports whether a save replaced the record's code whose hash
// was codeSHA256 and the record still holds the code that save wrote.
func replacedFrom(record *core.Record, codeSHA256 string) bool {
	var provenance Provenance
	return json.Unmarshal([]byte(record.GetString("authoring_provenance")), &provenance) == nil &&
		provenance.ReplacedCodeSHA256 == codeSHA256 &&
		provenance.YAMLSHA256 == CodeSHA256(record.GetString("code"))
}

// ParameterNames returns the names of a parameter list, in order.
func ParameterNames(parameters []ParameterSpec) []string {
	names := make([]string, 0, len(parameters))
	for _, parameter := range parameters {
		names = append(names, parameter.Name)
	}
	return names
}

// sourceCollections maps the record-backed source kinds to their collection.
var sourceCollections = map[string]string{
	SourceCredentialOffer:     "credentials",
	SourceUseCaseVerification: "use_cases_verifications",
}

func checkSourceRecords(app core.App, parameters []ParameterSpec, orgID string) error {
	for _, parameter := range parameters {
		collection, ok := sourceCollections[parameter.Source.Kind]
		if !ok {
			continue
		}
		if _, err := CheckRecordAccess(
			app,
			collection,
			parameter.Source.Identifier,
			orgID,
		); err != nil {
			return err
		}
	}
	return nil
}
