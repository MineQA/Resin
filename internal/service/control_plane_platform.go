package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Resinat/Resin/internal/cloudflare"
	"github.com/Resinat/Resin/internal/model"
	"github.com/Resinat/Resin/internal/node"
	"github.com/Resinat/Resin/internal/platform"
	"github.com/Resinat/Resin/internal/state"
)

// ------------------------------------------------------------------
// Platform
// ------------------------------------------------------------------

// PlatformResponse is the API response model for a platform.
type PlatformResponse struct {
	ID                               string   `json:"id"`
	Name                             string   `json:"name"`
	StickyTTL                        string   `json:"sticky_ttl"`
	RegexFilters                     []string `json:"regex_filters"`
	RegionFilters                    []string `json:"region_filters"`
	ProtocolFilters                  []string `json:"protocol_filters"`
	ExcludeProtocolFilters           []string `json:"exclude_protocol_filters"`
	RoutableNodeCount                int      `json:"routable_node_count"`
	ReverseProxyMissAction           string   `json:"reverse_proxy_miss_action"`
	ReverseProxyEmptyAccountBehavior string   `json:"reverse_proxy_empty_account_behavior"`
	ReverseProxyFixedAccountHeader   string   `json:"reverse_proxy_fixed_account_header"`
	AllocationPolicy                 string   `json:"allocation_policy"`
	PassiveCircuitBreakerDisabled    bool     `json:"passive_circuit_breaker_disabled"`
	QualityGrade                     string   `json:"quality_grade,omitempty"`
	QualityMinScore                  float64  `json:"quality_min_score,omitempty"`
	QualityCloudflareChallenged      *bool    `json:"quality_cloudflare_challenged,omitempty"`
	QualityCloudflareStatuses        []string `json:"quality_cloudflare_statuses,omitempty"`
	QualityCheckedSinceNs            int64    `json:"quality_checked_since_ns,omitempty"`
	QualityProfile                   string   `json:"quality_profile,omitempty"`
	UpdatedAt                        string   `json:"updated_at"`
}

func platformToResponse(p model.Platform) PlatformResponse {
	behavior := normalizePlatformEmptyAccountBehavior(p.ReverseProxyEmptyAccountBehavior)
	fixedHeader := normalizeHeaderFieldName(p.ReverseProxyFixedAccountHeader)
	var qualityCF *bool
	if p.QualityCloudflareChallenged != nil {
		v := *p.QualityCloudflareChallenged
		qualityCF = &v
	}
	return PlatformResponse{
		ID:                               p.ID,
		Name:                             p.Name,
		StickyTTL:                        time.Duration(p.StickyTTLNs).String(),
		RegexFilters:                     append([]string(nil), p.RegexFilters...),
		RegionFilters:                    append([]string(nil), p.RegionFilters...),
		ProtocolFilters:                  append([]string(nil), p.ProtocolFilters...),
		ExcludeProtocolFilters:           append([]string(nil), p.ExcludeProtocolFilters...),
		RoutableNodeCount:                0,
		ReverseProxyMissAction:           p.ReverseProxyMissAction,
		ReverseProxyEmptyAccountBehavior: behavior,
		ReverseProxyFixedAccountHeader:   fixedHeader,
		AllocationPolicy:                 p.AllocationPolicy,
		PassiveCircuitBreakerDisabled:    p.PassiveCircuitBreakerDisabled,
		QualityGrade:                     p.QualityGrade,
		QualityMinScore:                  p.QualityMinScore,
		QualityCloudflareChallenged:      qualityCF,
		QualityCloudflareStatuses:        append([]string(nil), p.QualityCloudflareStatuses...),
		QualityCheckedSinceNs:            p.QualityCheckedSinceNs,
		QualityProfile:                   p.QualityProfile,
		UpdatedAt:                        time.Unix(0, p.UpdatedAtNs).UTC().Format(time.RFC3339Nano),
	}
}

func (s *ControlPlaneService) withRoutableNodeCount(resp PlatformResponse) PlatformResponse {
	if s == nil || s.Pool == nil {
		return resp
	}
	plat, ok := s.Pool.GetPlatform(resp.ID)
	if !ok || plat == nil {
		return resp
	}
	resp.RoutableNodeCount = plat.View().Size()
	return resp
}

type platformConfig struct {
	Name                             string
	StickyTTLNs                      int64
	RegexFilters                     []string
	RegionFilters                    []string
	ProtocolFilters                  []string
	ExcludeProtocolFilters           []string
	ReverseProxyMissAction           string
	ReverseProxyEmptyAccountBehavior string
	ReverseProxyFixedAccountHeader   string
	AllocationPolicy                 string
	PassiveCircuitBreakerDisabled    bool
	QualityGrade                     string
	QualityMinScore                  float64
	QualityCloudflareChallenged      *bool
	QualityCloudflareStatuses        []string
	QualityCheckedSinceNs            int64
	QualityProfile                   string
}

func normalizePlatformMissAction(raw string) string {
	normalized := platform.NormalizeReverseProxyMissAction(raw)
	if normalized == "" {
		return ""
	}
	return string(normalized)
}

func normalizePlatformEmptyAccountBehavior(raw string) string {
	if platform.ReverseProxyEmptyAccountBehavior(raw).IsValid() {
		return raw
	}
	return string(platform.ReverseProxyEmptyAccountBehaviorRandom)
}

func (s *ControlPlaneService) defaultPlatformConfig(name string) platformConfig {
	return platformConfig{
		Name:                   name,
		StickyTTLNs:            int64(s.EnvCfg.DefaultPlatformStickyTTL),
		RegexFilters:           append([]string(nil), s.EnvCfg.DefaultPlatformRegexFilters...),
		RegionFilters:          append([]string(nil), s.EnvCfg.DefaultPlatformRegionFilters...),
		ProtocolFilters:        []string{},
		ExcludeProtocolFilters: []string{},
		ReverseProxyMissAction: s.EnvCfg.DefaultPlatformReverseProxyMissAction,
		ReverseProxyEmptyAccountBehavior: normalizePlatformEmptyAccountBehavior(
			s.EnvCfg.DefaultPlatformReverseProxyEmptyAccountBehavior,
		),
		ReverseProxyFixedAccountHeader: normalizeHeaderFieldName(
			s.EnvCfg.DefaultPlatformReverseProxyFixedAccountHeader,
		),
		AllocationPolicy:            s.EnvCfg.DefaultPlatformAllocationPolicy,
		QualityGrade:                "",
		QualityMinScore:             0,
		QualityCloudflareChallenged: nil,
		QualityCloudflareStatuses:   []string{},
		QualityCheckedSinceNs:       0,
		QualityProfile:              "",
	}
}

func platformConfigFromModel(mp model.Platform) platformConfig {
	var qualityCF *bool
	if mp.QualityCloudflareChallenged != nil {
		v := *mp.QualityCloudflareChallenged
		qualityCF = &v
	}
	return platformConfig{
		Name:                             mp.Name,
		StickyTTLNs:                      mp.StickyTTLNs,
		RegexFilters:                     append([]string(nil), mp.RegexFilters...),
		RegionFilters:                    append([]string(nil), mp.RegionFilters...),
		ProtocolFilters:                  append([]string(nil), mp.ProtocolFilters...),
		ExcludeProtocolFilters:           append([]string(nil), mp.ExcludeProtocolFilters...),
		ReverseProxyMissAction:           mp.ReverseProxyMissAction,
		ReverseProxyEmptyAccountBehavior: normalizePlatformEmptyAccountBehavior(mp.ReverseProxyEmptyAccountBehavior),
		ReverseProxyFixedAccountHeader:   normalizeHeaderFieldName(mp.ReverseProxyFixedAccountHeader),
		AllocationPolicy:                 mp.AllocationPolicy,
		PassiveCircuitBreakerDisabled:    mp.PassiveCircuitBreakerDisabled,
		QualityGrade:                     mp.QualityGrade,
		QualityMinScore:                  mp.QualityMinScore,
		QualityCloudflareChallenged:      qualityCF,
		QualityCloudflareStatuses:        append([]string(nil), mp.QualityCloudflareStatuses...),
		QualityCheckedSinceNs:            mp.QualityCheckedSinceNs,
		QualityProfile:                   mp.QualityProfile,
	}
}

func (cfg platformConfig) toModel(id string, updatedAtNs int64) model.Platform {
	var qualityCF *bool
	if cfg.QualityCloudflareChallenged != nil {
		v := *cfg.QualityCloudflareChallenged
		qualityCF = &v
	}
	return model.Platform{
		ID:                               id,
		Name:                             cfg.Name,
		StickyTTLNs:                      cfg.StickyTTLNs,
		RegexFilters:                     append([]string(nil), cfg.RegexFilters...),
		RegionFilters:                    append([]string(nil), cfg.RegionFilters...),
		ProtocolFilters:                  append([]string(nil), cfg.ProtocolFilters...),
		ExcludeProtocolFilters:           append([]string(nil), cfg.ExcludeProtocolFilters...),
		ReverseProxyMissAction:           cfg.ReverseProxyMissAction,
		ReverseProxyEmptyAccountBehavior: cfg.ReverseProxyEmptyAccountBehavior,
		ReverseProxyFixedAccountHeader:   cfg.ReverseProxyFixedAccountHeader,
		AllocationPolicy:                 cfg.AllocationPolicy,
		PassiveCircuitBreakerDisabled:    cfg.PassiveCircuitBreakerDisabled,
		QualityGrade:                     cfg.QualityGrade,
		QualityMinScore:                  cfg.QualityMinScore,
		QualityCloudflareChallenged:      qualityCF,
		QualityCloudflareStatuses:        append([]string(nil), cfg.QualityCloudflareStatuses...),
		QualityCheckedSinceNs:            cfg.QualityCheckedSinceNs,
		QualityProfile:                   cfg.QualityProfile,
		UpdatedAtNs:                      updatedAtNs,
	}
}

func (cfg platformConfig) toRuntime(id string) (*platform.Platform, error) {
	compiledRegexFilters, err := platform.CompileRegexFilters(cfg.RegexFilters)
	if err != nil {
		return nil, err
	}
	return platform.NewConfiguredPlatformWithQuality(
		id,
		cfg.Name,
		compiledRegexFilters,
		cfg.RegionFilters,
		cfg.ProtocolFilters,
		cfg.ExcludeProtocolFilters,
		cfg.StickyTTLNs,
		cfg.ReverseProxyMissAction,
		cfg.ReverseProxyEmptyAccountBehavior,
		cfg.ReverseProxyFixedAccountHeader,
		cfg.AllocationPolicy,
		cfg.PassiveCircuitBreakerDisabled,
		cfg.QualityGrade,
		cfg.QualityMinScore,
		cfg.QualityCloudflareChallenged,
		cfg.QualityCloudflareStatuses,
		cfg.QualityCheckedSinceNs,
		cfg.QualityProfile,
	), nil
}

func validatePlatformMissAction(raw string) *ServiceError {
	if normalizePlatformMissAction(raw) != "" {
		return nil
	}
	return invalidArg(fmt.Sprintf(
		"reverse_proxy_miss_action: must be %s or %s",
		platform.ReverseProxyMissActionTreatAsEmpty,
		platform.ReverseProxyMissActionReject,
	))
}

func validatePlatformEmptyAccountBehavior(raw string) *ServiceError {
	if platform.ReverseProxyEmptyAccountBehavior(raw).IsValid() {
		return nil
	}
	return invalidArg(fmt.Sprintf(
		"reverse_proxy_empty_account_behavior: must be %s, %s, or %s",
		platform.ReverseProxyEmptyAccountBehaviorRandom,
		platform.ReverseProxyEmptyAccountBehaviorFixedHeader,
		platform.ReverseProxyEmptyAccountBehaviorAccountHeaderRule,
	))
}

func normalizeHeaderFieldName(raw string) string {
	normalized, _, err := platform.NormalizeFixedAccountHeaders(raw)
	if err != nil {
		return strings.TrimSpace(raw)
	}
	return normalized
}

func validatePlatformEmptyAccountConfig(cfg *platformConfig) *ServiceError {
	if cfg == nil {
		return invalidArg("platform config is required")
	}
	if err := validatePlatformEmptyAccountBehavior(cfg.ReverseProxyEmptyAccountBehavior); err != nil {
		return err
	}
	normalizedFixedHeaders, fixedHeaders, err := platform.NormalizeFixedAccountHeaders(cfg.ReverseProxyFixedAccountHeader)
	if err != nil {
		return invalidArg("reverse_proxy_fixed_account_header: " + err.Error())
	}
	cfg.ReverseProxyFixedAccountHeader = normalizedFixedHeaders
	if cfg.ReverseProxyEmptyAccountBehavior == string(platform.ReverseProxyEmptyAccountBehaviorFixedHeader) &&
		len(fixedHeaders) == 0 {
		return invalidArg(
			"reverse_proxy_fixed_account_header: required when reverse_proxy_empty_account_behavior is FIXED_HEADER",
		)
	}
	return nil
}

func validatePlatformAllocationPolicy(raw string) *ServiceError {
	if platform.AllocationPolicy(raw).IsValid() {
		return nil
	}
	return invalidArg(fmt.Sprintf(
		"allocation_policy: must be %s, %s, or %s",
		platform.AllocationPolicyBalanced,
		platform.AllocationPolicyPreferLowLatency,
		platform.AllocationPolicyPreferIdleIP,
	))
}

func setPlatformStickyTTL(cfg *platformConfig, d time.Duration) *ServiceError {
	if d <= 0 {
		return invalidArg("sticky_ttl: must be > 0")
	}
	cfg.StickyTTLNs = int64(d)
	return nil
}

func setPlatformMissAction(cfg *platformConfig, missAction string) *ServiceError {
	if err := validatePlatformMissAction(missAction); err != nil {
		return err
	}
	cfg.ReverseProxyMissAction = normalizePlatformMissAction(missAction)
	return nil
}

func setPlatformEmptyAccountBehavior(cfg *platformConfig, behavior string) *ServiceError {
	if err := validatePlatformEmptyAccountBehavior(behavior); err != nil {
		return err
	}
	cfg.ReverseProxyEmptyAccountBehavior = behavior
	return nil
}

func setPlatformAllocationPolicy(cfg *platformConfig, policy string) *ServiceError {
	if err := validatePlatformAllocationPolicy(policy); err != nil {
		return err
	}
	cfg.AllocationPolicy = policy
	return nil
}

func validatePlatformConfig(cfg *platformConfig, validateRegionFilters bool) *ServiceError {
	if validateRegionFilters {
		if err := platform.ValidateRegionFilters(cfg.RegionFilters); err != nil {
			return invalidArg(err.Error())
		}
	}
	if err := validatePlatformProtocolFilters(cfg.ProtocolFilters, cfg.ExcludeProtocolFilters); err != nil {
		return err
	}
	if err := validatePlatformEmptyAccountConfig(cfg); err != nil {
		return err
	}
	if err := validateQualityGrade(cfg.QualityGrade); err != nil {
		return err
	}
	if err := validateQualityMinScore(cfg.QualityMinScore); err != nil {
		return err
	}
	if err := validateQualityCheckedSinceNs(cfg.QualityCheckedSinceNs); err != nil {
		return err
	}
	if err := validateQualityProfile(cfg.QualityProfile); err != nil {
		return err
	}
	return nil
}

// validatePlatformProtocolFilters checks that every entry in include/exclude
// is a recognised canonical protocol name. Overlap between include and exclude
// is allowed — at evaluation time exclusion wins.
func validatePlatformProtocolFilters(include, exclude []string) *ServiceError {
	for i, f := range include {
		if node.NormalizeProtocol(f) == "" {
			return invalidArg(fmt.Sprintf("protocol_filters[%d]: unsupported protocol %q", i, f))
		}
	}
	for i, f := range exclude {
		if node.NormalizeProtocol(f) == "" {
			return invalidArg(fmt.Sprintf("exclude_protocol_filters[%d]: unsupported protocol %q", i, f))
		}
	}
	return nil
}

// normalizeProtocolFilterSlice normalizes each value in a protocol filter slice
// to its canonical form and deduplicates. Invalid values are kept as-is (caller
// must validate via validatePlatformProtocolFilters first, or the invalid entry
// will survive into the slice for downstream rejection at evaluation time).
func normalizeProtocolFilterSlice(filters []string) []string {
	if filters == nil {
		return nil
	}
	seen := make(map[string]struct{}, len(filters))
	out := make([]string, 0, len(filters))
	for _, f := range filters {
		c := node.NormalizeProtocol(f)
		if c == "" {
			c = f // keep original for validation error messaging
		}
		if _, dup := seen[c]; dup {
			continue
		}
		seen[c] = struct{}{}
		out = append(out, c)
	}
	return out
}

func (s *ControlPlaneService) compileAndUpsertPlatform(id string, cfg platformConfig) (model.Platform, *platform.Platform, *ServiceError) {
	if err := platform.ValidatePlatformName(cfg.Name); err != nil {
		return model.Platform{}, nil, invalidArg("name: " + err.Error())
	}

	plat, err := cfg.toRuntime(id)
	if err != nil {
		return model.Platform{}, nil, invalidArg(err.Error())
	}
	mp := cfg.toModel(id, time.Now().UnixNano())
	if err := s.Engine.UpsertPlatform(mp); err != nil {
		if errors.Is(err, state.ErrConflict) {
			return model.Platform{}, nil, conflict("platform name already exists")
		}
		if strings.HasPrefix(err.Error(), "platform name: ") {
			return model.Platform{}, nil, invalidArg("name: " + strings.TrimPrefix(err.Error(), "platform name: "))
		}
		return model.Platform{}, nil, internal("persist platform", err)
	}
	return mp, plat, nil
}

// ListPlatforms returns all platforms from the database.
func (s *ControlPlaneService) ListPlatforms() ([]PlatformResponse, error) {
	platforms, err := s.Engine.ListPlatforms()
	if err != nil {
		return nil, internal("list platforms", err)
	}
	resp := make([]PlatformResponse, len(platforms))
	for i, p := range platforms {
		resp[i] = s.withRoutableNodeCount(platformToResponse(p))
	}
	return resp, nil
}

func (s *ControlPlaneService) getPlatformModel(id string) (*model.Platform, error) {
	p, err := s.Engine.GetPlatform(id)
	if err != nil {
		if errors.Is(err, state.ErrNotFound) {
			return nil, notFound("platform not found")
		}
		return nil, internal("get platform", err)
	}
	return p, nil
}

// GetPlatform returns a single platform by ID.
func (s *ControlPlaneService) GetPlatform(id string) (*PlatformResponse, error) {
	mp, err := s.getPlatformModel(id)
	if err != nil {
		return nil, err
	}
	r := s.withRoutableNodeCount(platformToResponse(*mp))
	return &r, nil
}

// CreatePlatformRequest holds create platform parameters.
type CreatePlatformRequest struct {
	Name                             *string  `json:"name"`
	StickyTTL                        *string  `json:"sticky_ttl"`
	RegexFilters                     []string `json:"regex_filters"`
	RegionFilters                    []string `json:"region_filters"`
	ProtocolFilters                  []string `json:"protocol_filters"`
	ExcludeProtocolFilters           []string `json:"exclude_protocol_filters"`
	ReverseProxyMissAction           *string  `json:"reverse_proxy_miss_action"`
	ReverseProxyEmptyAccountBehavior *string  `json:"reverse_proxy_empty_account_behavior"`
	ReverseProxyFixedAccountHeader   *string  `json:"reverse_proxy_fixed_account_header"`
	AllocationPolicy                 *string  `json:"allocation_policy"`
	PassiveCircuitBreakerDisabled    *bool    `json:"passive_circuit_breaker_disabled"`
	QualityGrade                     *string  `json:"quality_grade"`
	QualityMinScore                  *float64 `json:"quality_min_score"`
	QualityCloudflareChallenged      *bool    `json:"quality_cloudflare_challenged,omitempty"`
	QualityCloudflareStatuses        []string `json:"quality_cloudflare_statuses,omitempty"`
	QualityCheckedSinceNs            *int64   `json:"quality_checked_since_ns"`
	QualityProfile                   *string  `json:"quality_profile"`
}

// CreatePlatform creates a new platform.
func (s *ControlPlaneService) CreatePlatform(req CreatePlatformRequest) (*PlatformResponse, error) {
	// Validate name.
	if req.Name == nil {
		return nil, invalidArg("name is required")
	}
	name := platform.NormalizePlatformName(*req.Name)
	if name == "" {
		return nil, invalidArg("name is required")
	}
	if err := platform.ValidatePlatformName(name); err != nil {
		return nil, invalidArg("name: " + err.Error())
	}
	if name == platform.DefaultPlatformName {
		return nil, conflict("cannot use reserved name 'Default'")
	}

	// Apply defaults from env and overlay request fields.
	cfg := s.defaultPlatformConfig(name)
	if req.StickyTTL != nil {
		d, err := time.ParseDuration(*req.StickyTTL)
		if err != nil {
			return nil, invalidArg("sticky_ttl: " + err.Error())
		}
		if err := setPlatformStickyTTL(&cfg, d); err != nil {
			return nil, err
		}
	}
	if req.RegexFilters != nil {
		cfg.RegexFilters = req.RegexFilters
	}
	if req.RegionFilters != nil {
		cfg.RegionFilters = req.RegionFilters
	}
	if req.ProtocolFilters != nil {
		cfg.ProtocolFilters = normalizeProtocolFilterSlice(req.ProtocolFilters)
	}
	if req.ExcludeProtocolFilters != nil {
		cfg.ExcludeProtocolFilters = normalizeProtocolFilterSlice(req.ExcludeProtocolFilters)
	}
	if req.ReverseProxyMissAction != nil {
		if err := setPlatformMissAction(&cfg, *req.ReverseProxyMissAction); err != nil {
			return nil, err
		}
	}
	if req.ReverseProxyEmptyAccountBehavior != nil {
		if err := setPlatformEmptyAccountBehavior(&cfg, *req.ReverseProxyEmptyAccountBehavior); err != nil {
			return nil, err
		}
	}
	if req.ReverseProxyFixedAccountHeader != nil {
		cfg.ReverseProxyFixedAccountHeader = *req.ReverseProxyFixedAccountHeader
	}
	if req.AllocationPolicy != nil {
		if err := setPlatformAllocationPolicy(&cfg, *req.AllocationPolicy); err != nil {
			return nil, err
		}
	}
	if req.PassiveCircuitBreakerDisabled != nil {
		cfg.PassiveCircuitBreakerDisabled = *req.PassiveCircuitBreakerDisabled
	}
	if req.QualityGrade != nil {
		if err := validateQualityGrade(*req.QualityGrade); err != nil {
			return nil, err
		}
		cfg.QualityGrade = *req.QualityGrade
	}
	if req.QualityMinScore != nil {
		if err := validateQualityMinScore(*req.QualityMinScore); err != nil {
			return nil, err
		}
		cfg.QualityMinScore = *req.QualityMinScore
	}
	if req.QualityCloudflareChallenged != nil {
		v := *req.QualityCloudflareChallenged
		cfg.QualityCloudflareChallenged = &v
	}
	if req.QualityCheckedSinceNs != nil {
		if err := validateQualityCheckedSinceNs(*req.QualityCheckedSinceNs); err != nil {
			return nil, err
		}
		cfg.QualityCheckedSinceNs = *req.QualityCheckedSinceNs
	}
	if req.QualityProfile != nil {
		if err := validateQualityProfile(*req.QualityProfile); err != nil {
			return nil, err
		}
		cfg.QualityProfile = *req.QualityProfile
	}
	if req.QualityCloudflareStatuses != nil {
		normalized, err := cloudflare.NormalizeSet(req.QualityCloudflareStatuses)
		if err != nil {
			return nil, invalidArg(err.Error())
		}
		cfg.QualityCloudflareStatuses = normalized
	}
	if err := validatePlatformConfig(&cfg, true); err != nil {
		return nil, err
	}

	id := uuid.New().String()
	mp, plat, svcErr := s.compileAndUpsertPlatform(id, cfg)
	if svcErr != nil {
		return nil, svcErr
	}

	// Register in topology pool.
	// Build the routable view before publish so concurrent readers don't observe
	// a newly created platform with an empty view.
	s.Pool.RebuildPlatform(plat)
	s.Pool.RegisterPlatform(plat)

	r := s.withRoutableNodeCount(platformToResponse(mp))
	return &r, nil
}

var platformPatchNullableFields = map[string]bool{
	"quality_cloudflare_challenged": true,
}

// UpdatePlatform applies a constrained partial patch to a platform.
// This is not RFC 7396 JSON Merge Patch: patch must be a non-empty object.
// Null values are rejected except for nullable tri-state fields such as
// quality_cloudflare_challenged, where null means "no filter".
func (s *ControlPlaneService) UpdatePlatform(id string, patchJSON json.RawMessage) (*PlatformResponse, error) {
	patch, verr := parseMergePatch(patchJSON)
	if verr != nil {
		return nil, verr
	}
	if err := patch.validateFieldsAllowingNull(platformPatchAllowedFields, platformPatchNullableFields, func(key string) string {
		return fmt.Sprintf("field %q is read-only or unknown", key)
	}); err != nil {
		return nil, err
	}

	// Load current.
	current, err := s.getPlatformModel(id)
	if err != nil {
		return nil, err
	}
	if current.ID == platform.DefaultPlatformID {
		if nameVal, ok := patch["name"]; ok {
			nameStr, _ := nameVal.(string)
			if nameStr != platform.DefaultPlatformName {
				return nil, conflict("cannot rename Default platform")
			}
		}
	}

	cfg := platformConfigFromModel(*current)

	// Apply patch to current config.
	if nameStr, ok, err := patch.optionalNonEmptyString("name"); err != nil {
		return nil, err
	} else if ok {
		cfg.Name = platform.NormalizePlatformName(nameStr)
		if err := platform.ValidatePlatformName(cfg.Name); err != nil {
			return nil, invalidArg("name: " + err.Error())
		}
		if cfg.Name == platform.DefaultPlatformName && current.ID != platform.DefaultPlatformID {
			return nil, conflict("cannot use reserved name 'Default'")
		}
	}

	if d, ok, err := patch.optionalDurationString("sticky_ttl"); err != nil {
		return nil, err
	} else if ok {
		if err := setPlatformStickyTTL(&cfg, d); err != nil {
			return nil, err
		}
	}

	if filters, ok, err := patch.optionalStringSlice("regex_filters"); err != nil {
		return nil, err
	} else if ok {
		cfg.RegexFilters = filters
	}

	regionFiltersPatched := false
	if filters, ok, err := patch.optionalStringSlice("region_filters"); err != nil {
		return nil, err
	} else if ok {
		regionFiltersPatched = true
		cfg.RegionFilters = filters
	}

	if filters, ok, err := patch.optionalStringSlice("protocol_filters"); err != nil {
		return nil, err
	} else if ok {
		cfg.ProtocolFilters = normalizeProtocolFilterSlice(filters)
	}

	if filters, ok, err := patch.optionalStringSlice("exclude_protocol_filters"); err != nil {
		return nil, err
	} else if ok {
		cfg.ExcludeProtocolFilters = normalizeProtocolFilterSlice(filters)
	}

	if ma, ok, err := patch.optionalString("reverse_proxy_miss_action"); err != nil {
		return nil, err
	} else if ok {
		if err := setPlatformMissAction(&cfg, ma); err != nil {
			return nil, err
		}
	}
	if behavior, ok, err := patch.optionalString("reverse_proxy_empty_account_behavior"); err != nil {
		return nil, err
	} else if ok {
		if err := setPlatformEmptyAccountBehavior(&cfg, behavior); err != nil {
			return nil, err
		}
	}
	if fixedHeader, ok, err := patch.optionalString("reverse_proxy_fixed_account_header"); err != nil {
		return nil, err
	} else if ok {
		cfg.ReverseProxyFixedAccountHeader = fixedHeader
	}

	if ap, ok, err := patch.optionalString("allocation_policy"); err != nil {
		return nil, err
	} else if ok {
		if err := setPlatformAllocationPolicy(&cfg, ap); err != nil {
			return nil, err
		}
	}
	if disabled, ok, err := patch.optionalBool("passive_circuit_breaker_disabled"); err != nil {
		return nil, err
	} else if ok {
		cfg.PassiveCircuitBreakerDisabled = disabled
	}
	if gradeStr, ok, err := patch.optionalString("quality_grade"); err != nil {
		return nil, err
	} else if ok {
		if err := validateQualityGrade(gradeStr); err != nil {
			return nil, err
		}
		cfg.QualityGrade = gradeStr
	}
	if minScoreVal, ok, err := patch.optionalFloat64("quality_min_score"); err != nil {
		return nil, err
	} else if ok {
		if err := validateQualityMinScore(minScoreVal); err != nil {
			return nil, err
		}
		cfg.QualityMinScore = minScoreVal
	}
	if cfChallenged, ok, err := patch.optionalNullableBool("quality_cloudflare_challenged"); err != nil {
		return nil, err
	} else if ok {
		cfg.QualityCloudflareChallenged = cfChallenged
	}
	if checkedSince, ok, err := patch.optionalInt64("quality_checked_since_ns"); err != nil {
		return nil, err
	} else if ok {
		if err := validateQualityCheckedSinceNs(checkedSince); err != nil {
			return nil, err
		}
		cfg.QualityCheckedSinceNs = checkedSince
	}
	if profileStr, ok, err := patch.optionalString("quality_profile"); err != nil {
		return nil, err
	} else if ok {
		if err := validateQualityProfile(profileStr); err != nil {
			return nil, err
		}
		cfg.QualityProfile = profileStr
	}
	if statusesPatch, ok, err := patch.optionalStringSlice("quality_cloudflare_statuses"); err != nil {
		return nil, err
	} else if ok {
		normalized, err := cloudflare.NormalizeSet(statusesPatch)
		if err != nil {
			return nil, invalidArg(err.Error())
		}
		cfg.QualityCloudflareStatuses = normalized
	}
	if err := validatePlatformConfig(&cfg, regionFiltersPatched); err != nil {
		return nil, err
	}

	mp, plat, svcErr := s.compileAndUpsertPlatform(id, cfg)
	if svcErr != nil {
		return nil, svcErr
	}

	// Replace in topology pool.
	if err := s.Pool.ReplacePlatform(plat); err != nil {
		return nil, internal("replace platform in pool", err)
	}

	r := s.withRoutableNodeCount(platformToResponse(mp))
	return &r, nil
}

// DeletePlatform deletes a platform.
func (s *ControlPlaneService) DeletePlatform(id string) error {
	if id == platform.DefaultPlatformID {
		return conflict("cannot delete Default platform")
	}

	if err := s.Engine.DeletePlatform(id); err != nil {
		if errors.Is(err, state.ErrNotFound) {
			return notFound("platform not found")
		}
		return internal("delete platform", err)
	}
	s.Pool.UnregisterPlatform(id)
	return nil
}

// ResetPlatformToDefault resets a platform to env defaults.
func (s *ControlPlaneService) ResetPlatformToDefault(id string) (*PlatformResponse, error) {
	name, err := s.Engine.GetPlatformName(id)
	if err != nil {
		if errors.Is(err, state.ErrNotFound) {
			return nil, notFound("platform not found")
		}
		return nil, internal("get platform", err)
	}

	cfg := s.defaultPlatformConfig(name)
	mp, plat, svcErr := s.compileAndUpsertPlatform(id, cfg)
	if svcErr != nil {
		return nil, svcErr
	}

	if err := s.Pool.ReplacePlatform(plat); err != nil {
		return nil, internal("replace platform in pool", err)
	}

	r := s.withRoutableNodeCount(platformToResponse(mp))
	return &r, nil
}

// RebuildPlatformView triggers a full rebuild of the platform's routable view.
func (s *ControlPlaneService) RebuildPlatformView(id string) error {
	plat, ok := s.Pool.GetPlatform(id)
	if !ok {
		return notFound("platform not found")
	}
	s.Pool.RebuildPlatform(plat)
	return nil
}

// PreviewFilterRequest holds preview filter parameters.
type PreviewFilterRequest struct {
	PlatformID   *string             `json:"platform_id"`
	PlatformSpec *PlatformSpecFilter `json:"platform_spec"`
}

type PlatformSpecFilter struct {
	RegexFilters                []string `json:"regex_filters"`
	RegionFilters               []string `json:"region_filters"`
	ProtocolFilters             []string `json:"protocol_filters"`
	ExcludeProtocolFilters      []string `json:"exclude_protocol_filters"`
	QualityGrade                string   `json:"quality_grade,omitempty"`
	QualityMinScore             float64  `json:"quality_min_score,omitempty"`
	QualityCloudflareChallenged *bool    `json:"quality_cloudflare_challenged,omitempty"`
	QualityCloudflareStatuses   []string `json:"quality_cloudflare_statuses,omitempty"`
	QualityCheckedSinceNs       int64    `json:"quality_checked_since_ns,omitempty"`
	QualityProfile              string   `json:"quality_profile,omitempty"`
}

// NodeSummary is the API response for a node.
type NodeSummary struct {
	NodeHash                         string    `json:"node_hash"`
	CreatedAt                        string    `json:"created_at"`
	Protocol                         string    `json:"protocol,omitempty"`
	Enabled                          bool      `json:"enabled"`
	DisplayTag                       string    `json:"display_tag,omitempty"`
	ChainProxy                       bool      `json:"chain_proxy"`
	RelayNodeHash                    string    `json:"relay_node_hash,omitempty"`
	RelayNodeTag                     string    `json:"relay_node_tag,omitempty"`
	HasOutbound                      bool      `json:"has_outbound"`
	LastError                        string    `json:"last_error,omitempty"`
	CircuitOpenSince                 *string   `json:"circuit_open_since"`
	FailureCount                     int       `json:"failure_count"`
	EgressIP                         string    `json:"egress_ip,omitempty"`
	Region                           string    `json:"region,omitempty"`
	LastEgressUpdate                 string    `json:"last_egress_update,omitempty"`
	LastLatencyProbeAttempt          string    `json:"last_latency_probe_attempt,omitempty"`
	LastAuthorityLatencyProbeAttempt string    `json:"last_authority_latency_probe_attempt,omitempty"`
	ReferenceLatencyMs               *float64  `json:"reference_latency_ms,omitempty"`
	LastEgressUpdateAttempt          string    `json:"last_egress_update_attempt,omitempty"`
	Tags                             []NodeTag `json:"tags"`

	Quality *NodeQualitySummary `json:"quality,omitempty"`
}

// NodeQualitySummary is the API response summary for active proxy quality checks.
// Field names keep the quality_* prefix for compatibility with list/filter UI naming.
type NodeQualitySummary struct {
	Profile                 string  `json:"quality_profile,omitempty"`
	Grade                   string  `json:"quality_grade"`
	Score                   float64 `json:"quality_score"`
	Unstable                bool    `json:"quality_unstable"`
	ServiceReachable        bool    `json:"quality_service_reachable"`
	APIReachable            bool    `json:"quality_api_reachable"`
	CloudflareChallenged    bool    `json:"quality_cloudflare_challenged"`
	CloudflareChallengeType string  `json:"quality_cloudflare_challenge_type,omitempty"`
	AvgLatencyMs            float64 `json:"quality_avg_latency_ms,omitempty"`
	LastChecked             string  `json:"quality_last_checked,omitempty"`
	LastError               string  `json:"quality_last_error,omitempty"`
	// QualityCloudflareStatus is the canonical aggregate CF observation outcome.
	// Accepted public values: "clean", "not_detected", "js_challenge",
	// "captcha_challenge", "block", "challenge", "ng", "unchecked".
	// Empty/unchecked legacy rows are normalized to "unchecked" for display.
	// This is the persisted authoritative status, replacing the old
	// service-reachability derivation.
	QualityCloudflareStatus string `json:"quality_cloudflare_status,omitempty"`
	// QualityScoringPolicyVersion records the scoring policy version that
	// produced this result. 0 means legacy (no breakdown available).
	QualityScoringPolicyVersion int `json:"quality_scoring_policy_version,omitempty"`
	// QualityScoreBreakdown is the compact JSON breakdown from the scoring engine.
	// It is typed as json.RawMessage for direct serialization without
	// double-encoding the JSON string. Omitted when nil or empty.
	// Invalid stored JSON is omitted so it cannot break the outer API response.
	QualityScoreBreakdown *json.RawMessage `json:"quality_score_breakdown,omitempty"`
}

// IsHealthyAndEnabled follows the node-summary health rule used by API/UI
// aggregates: enabled, outbound-ready, and not circuit-open.
func (n NodeSummary) IsHealthyAndEnabled() bool {
	return n.Enabled && n.HasOutbound && n.CircuitOpenSince == nil
}

type NodeTag struct {
	SubscriptionID          string `json:"subscription_id"`
	SubscriptionName        string `json:"subscription_name"`
	Tag                     string `json:"tag"`
	SubscriptionCreatedAtNs int64  `json:"-"`
}

func (s *ControlPlaneService) nodeEntryToSummary(h node.Hash, entry *node.NodeEntry) NodeSummary {
	ns := NodeSummary{
		NodeHash:     h.Hex(),
		CreatedAt:    entry.CreatedAt.UTC().Format(time.RFC3339Nano),
		Protocol:     node.RawOptionsProtocol(entry.RawOptions),
		Enabled:      true,
		ChainProxy:   entry.RoutingRole() == node.RoleChain,
		HasOutbound:  entry.HasOutbound(),
		LastError:    entry.GetLastError(),
		FailureCount: int(entry.FailureCount.Load()),
	}

	if s != nil && s.Pool != nil {
		ns.Enabled = !s.Pool.IsNodeDisabled(h)
		ns.DisplayTag = s.Pool.ResolveNodeDisplayTag(h)
	}
	if ns.ChainProxy {
		if ptr := entry.Outbound.Load(); ptr != nil {
			if bound, ok := (*ptr).(interface {
				RoutingVersion() uint64
				BoundRelay() node.Hash
			}); ok && bound.RoutingVersion() == entry.RoutingVersion() {
				if relay := bound.BoundRelay(); !relay.IsZero() {
					ns.RelayNodeHash = relay.Hex()
					ns.RelayNodeTag = s.Pool.ResolveNodeDisplayTag(relay)
				}
			}
		}
	}

	if cos := entry.CircuitOpenSince.Load(); cos > 0 {
		t := time.Unix(0, cos).UTC().Format(time.RFC3339Nano)
		ns.CircuitOpenSince = &t
	}

	egressIP := entry.GetEgressIP()
	if egressIP.IsValid() {
		ns.EgressIP = egressIP.String()
		ns.Region = entry.GetRegion(nil)
		if s.GeoIP != nil {
			ns.Region = entry.GetRegion(s.GeoIP.Lookup)
		}
	}

	if leu := entry.LastEgressUpdate.Load(); leu > 0 {
		ns.LastEgressUpdate = time.Unix(0, leu).UTC().Format(time.RFC3339Nano)
	}
	if lastAny := entry.LastLatencyProbeAttempt.Load(); lastAny > 0 {
		ns.LastLatencyProbeAttempt = time.Unix(0, lastAny).UTC().Format(time.RFC3339Nano)
	}
	if lastAuthority := entry.LastAuthorityLatencyProbeAttempt.Load(); lastAuthority > 0 {
		ns.LastAuthorityLatencyProbeAttempt = time.Unix(0, lastAuthority).UTC().Format(time.RFC3339Nano)
	}
	if s != nil && s.RuntimeCfg != nil {
		if cfg := s.RuntimeCfg.Load(); cfg != nil {
			if avgMs, ok := node.AverageEWMAForDomainsMs(entry, cfg.LatencyAuthorities); ok {
				ns.ReferenceLatencyMs = &avgMs
			}
		}
	}
	if lastEgressAttempt := entry.LastEgressUpdateAttempt.Load(); lastEgressAttempt > 0 {
		ns.LastEgressUpdateAttempt = time.Unix(0, lastEgressAttempt).UTC().Format(time.RFC3339Nano)
	}

	// Build tags.
	subIDs := entry.SubscriptionIDs()
	for _, subID := range subIDs {
		sub := s.SubMgr.Lookup(subID)
		if sub == nil {
			continue
		}
		managed, ok := sub.ManagedNodes().LoadNode(h)
		if !ok {
			continue
		}
		tags := managed.Tags
		for _, tag := range tags {
			ns.Tags = append(ns.Tags, NodeTag{
				SubscriptionID:          subID,
				SubscriptionName:        sub.Name(),
				Tag:                     sub.Name() + "/" + tag,
				SubscriptionCreatedAtNs: sub.CreatedAtNs,
			})
		}
	}
	// Quality check summary.
	if q := entry.GetQuality(); q != nil {
		// Normalize empty/legacy cloudflare_status to "unchecked" for display.
		cfStatus := q.CloudflareStatus
		if cfStatus == "" {
			cfStatus = "unchecked"
		}
		// Decode score_breakdown for API projection. Invalid persisted JSON is
		// omitted so json.Marshal of the surrounding response cannot fail.
		var breakdown *json.RawMessage
		if q.ScoreBreakdown != "" && json.Valid([]byte(q.ScoreBreakdown)) {
			raw := json.RawMessage(q.ScoreBreakdown)
			breakdown = &raw
		}
		quality := &NodeQualitySummary{
			Profile:                     q.Profile,
			Grade:                       q.Grade,
			Score:                       q.Score,
			Unstable:                    q.Unstable,
			ServiceReachable:            q.ServiceReachable,
			APIReachable:                q.APIReachable,
			CloudflareChallenged:        q.CloudflareChallenged,
			CloudflareChallengeType:     q.CloudflareChallengeType,
			AvgLatencyMs:                q.AvgLatencyMs,
			LastError:                   q.LastError,
			QualityCloudflareStatus:     cfStatus,
			QualityScoringPolicyVersion: q.ScoringPolicyVersion,
			QualityScoreBreakdown:       breakdown,
		}
		if q.LastCheckedNs > 0 {
			quality.LastChecked = time.Unix(0, q.LastCheckedNs).UTC().Format(time.RFC3339Nano)
		}
		ns.Quality = quality
	}

	if ns.Tags == nil {
		ns.Tags = []NodeTag{}
	}
	return ns
}

// PreviewFilter returns nodes matching the given filter spec.
func (s *ControlPlaneService) PreviewFilter(req PreviewFilterRequest) ([]NodeSummary, error) {
	hasPlatformID := req.PlatformID != nil && *req.PlatformID != ""
	hasPlatformSpec := req.PlatformSpec != nil

	if hasPlatformID == hasPlatformSpec {
		return nil, invalidArg("exactly one of platform_id or platform_spec is required")
	}

	var regexFilters node.TagFilter
	var regionFilters []string
	var protocolFilters []string
	var excludeProtocolFilters []string
	var qualityGrade string
	var qualityMinScore float64
	var qualityCloudflareChallenged *bool
	var qualityCloudflareStatuses []string
	var qualityCheckedSinceNs int64
	var qualityProfile string

	if hasPlatformID {
		plat, ok := s.Pool.GetPlatform(*req.PlatformID)
		if !ok {
			return nil, notFound("platform not found")
		}
		regexFilters = plat.RegexFilters
		regionFilters = plat.RegionFilters
		protocolFilters = plat.ProtocolFilters
		excludeProtocolFilters = plat.ExcludeProtocolFilters
		qualityGrade = plat.QualityGrade
		qualityMinScore = plat.QualityMinScore
		qualityCloudflareChallenged = plat.QualityCloudflareChallenged
		qualityCloudflareStatuses = plat.QualityCloudflareStatuses
		qualityCheckedSinceNs = plat.QualityCheckedSinceNs
		qualityProfile = plat.QualityProfile
	} else {
		compiled, err := platform.CompileRegexFilters(req.PlatformSpec.RegexFilters)
		if err != nil {
			return nil, invalidArg(err.Error())
		}
		regexFilters = compiled
		regionFilters = req.PlatformSpec.RegionFilters
		if err := platform.ValidateRegionFilters(regionFilters); err != nil {
			return nil, invalidArg(err.Error())
		}
		// Validate and normalize protocol filters from spec.
		if err := validatePlatformProtocolFilters(
			req.PlatformSpec.ProtocolFilters,
			req.PlatformSpec.ExcludeProtocolFilters,
		); err != nil {
			return nil, err
		}
		protocolFilters = normalizeProtocolFilterSlice(req.PlatformSpec.ProtocolFilters)
		excludeProtocolFilters = normalizeProtocolFilterSlice(req.PlatformSpec.ExcludeProtocolFilters)
		// Quality filters from spec.
		if err := validateQualityGrade(req.PlatformSpec.QualityGrade); err != nil {
			return nil, err
		}
		qualityGrade = req.PlatformSpec.QualityGrade
		if err := validateQualityMinScore(req.PlatformSpec.QualityMinScore); err != nil {
			return nil, err
		}
		qualityMinScore = req.PlatformSpec.QualityMinScore
		if req.PlatformSpec.QualityCloudflareChallenged != nil {
			v := *req.PlatformSpec.QualityCloudflareChallenged
			qualityCloudflareChallenged = &v
		}
		if req.PlatformSpec.QualityCloudflareStatuses != nil {
			normalized, err := cloudflare.NormalizeSet(req.PlatformSpec.QualityCloudflareStatuses)
			if err != nil {
				return nil, invalidArg(err.Error())
			}
			qualityCloudflareStatuses = normalized
		}
		if err := validateQualityCheckedSinceNs(req.PlatformSpec.QualityCheckedSinceNs); err != nil {
			return nil, err
		}
		qualityCheckedSinceNs = req.PlatformSpec.QualityCheckedSinceNs
		if err := validateQualityProfile(req.PlatformSpec.QualityProfile); err != nil {
			return nil, err
		}
		qualityProfile = req.PlatformSpec.QualityProfile
	}

	var subLookup node.SubLookupFunc
	if s.Pool != nil {
		subLookup = s.Pool.MakeSubLookup()
	}
	var result []NodeSummary
	s.Pool.Range(func(h node.Hash, entry *node.NodeEntry) bool {
		if !entry.MatchTagFilter(regexFilters, subLookup) {
			return true
		}
		if len(regionFilters) > 0 {
			region := entry.GetRegion(nil)
			if s.GeoIP != nil {
				region = entry.GetRegion(s.GeoIP.Lookup)
			}
			if !platform.MatchRegionFilter(region, regionFilters) {
				return true
			}
		}
		// Protocol filters.
		if len(protocolFilters) > 0 || len(excludeProtocolFilters) > 0 {
			canonical := node.RawOptionsProtocol(entry.RawOptions)
			if canonical == "" {
				return true
			}
			if len(protocolFilters) > 0 {
				inInclude := false
				for _, f := range protocolFilters {
					if f == canonical {
						inInclude = true
						break
					}
				}
				if !inInclude {
					return true
				}
			}
			if len(excludeProtocolFilters) > 0 {
				for _, f := range excludeProtocolFilters {
					if f == canonical {
						return true
					}
				}
			}
		}
		// Quality filters.
		if !matchNodeQualityFilters(entry, qualityGrade, qualityMinScore, qualityCloudflareChallenged, qualityCloudflareStatuses, qualityCheckedSinceNs, qualityProfile) {
			return true
		}
		result = append(result, s.nodeEntryToSummary(h, entry))
		return true
	})
	return result, nil
}

// matchNodeQualityFilters checks a node entry against quality filter criteria.
// This mirrors platform.matchQualityFilters for use in PreviewFilter.
func matchNodeQualityFilters(entry *node.NodeEntry, qualityGrade string, qualityMinScore float64, qualityCloudflareChallenged *bool, qualityCloudflareStatuses []string, qualityCheckedSinceNs int64, qualityProfile string) bool {
	if qualityGrade == "" && qualityMinScore == 0 &&
		qualityCloudflareChallenged == nil && len(qualityCloudflareStatuses) == 0 &&
		qualityCheckedSinceNs == 0 &&
		qualityProfile == "" {
		return true
	}
	q := entry.GetQuality()
	if q == nil {
		return false
	}
	if qualityGrade != "" && q.Grade != qualityGrade {
		return false
	}
	if qualityMinScore > 0 && q.Score < qualityMinScore {
		return false
	}
	if qualityCloudflareChallenged != nil && q.CloudflareChallenged != *qualityCloudflareChallenged {
		return false
	}
	// Quality cloudflare statuses filter: OR within selected statuses.
	if len(qualityCloudflareStatuses) > 0 {
		cfStatus := q.CloudflareStatus
		if cfStatus == "" {
			cfStatus = "unchecked"
		}
		matched := false
		for _, s := range qualityCloudflareStatuses {
			if s == cfStatus {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if qualityCheckedSinceNs > 0 && q.LastCheckedNs < qualityCheckedSinceNs {
		return false
	}
	if qualityProfile != "" && q.Profile != qualityProfile {
		return false
	}
	return true
}

// --- Quality filter validation helpers ---

// validateQualityGrade validates that grade is empty (no filter) or one of
// the actual proxy-check grades: A, B, C, D, or F.
func validateQualityGrade(grade string) *ServiceError {
	if grade == "" {
		return nil
	}
	switch grade {
	case "A", "B", "C", "D", "F":
		return nil
	default:
		return invalidArg("quality_grade: must be empty or one of A, B, C, D, F")
	}
}

// validateQualityMinScore validates that min score is 0 (no filter) or 0..100.
func validateQualityMinScore(score float64) *ServiceError {
	if score == 0 {
		return nil
	}
	if score < 0 || score > 100 {
		return invalidArg("quality_min_score: must be 0 or between 0 and 100")
	}
	return nil
}

// validateQualityCheckedSinceNs validates that checked_since_ns >= 0.
func validateQualityCheckedSinceNs(ns int64) *ServiceError {
	if ns < 0 {
		return invalidArg("quality_checked_since_ns: must be >= 0")
	}
	return nil
}

// validateQualityProfile validates that profile is empty (no filter) or a built-in profile.
func validateQualityProfile(profile string) *ServiceError {
	if profile == "" {
		return nil
	}
	if !platform.IsBuiltInQualityProfile(profile) {
		return invalidArg("quality_profile: must be empty or a built-in profile")
	}
	return nil
}

// deriveCloudflareStatus is retained as a compatibility shim for existing
// callers but is no longer used in the main nodeEntryToSummary path.
// The authoritative status is now the persisted CloudflareStatus field.
// Legacy rows with empty status normalize to "unchecked".
func deriveCloudflareStatus(q *model.NodeQuality) string {
	if q.CloudflareStatus != "" {
		return q.CloudflareStatus
	}
	return "unchecked"
}
