package fs

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	apifs "github.com/tidbcloud/ti-cli/internal/api/fs"
	"github.com/tidbcloud/ti-cli/internal/apperr"
	"github.com/tidbcloud/ti-cli/internal/authz"
	"github.com/tidbcloud/ti-cli/internal/config"
	"github.com/tidbcloud/ti-cli/internal/dryrun"
	"github.com/tidbcloud/ti-cli/internal/fs/fscred"
)

type CreateLayerOptions struct {
	Profile      *config.Profile
	BaseRootPath string
	LayerName    string
	Tags         []string
	TTL          string
	ActorID      string
}

type DescribeLayerOptions struct {
	Profile *config.Profile
	LayerID string
}

type ListLayersOptions struct {
	Profile *config.Profile
}

type ForkLayerOptions struct {
	Profile        *config.Profile
	ParentLayerRef string
	LayerName      string
	Tags           []string
	TTL            string
	ActorID        string
}

type DeleteLayerOptions struct {
	Profile  *config.Profile
	LayerRef string
	Force    bool
}

type LayerActionOptions struct {
	Profile *config.Profile
	LayerID string
}

type LayerResult struct {
	apifs.FSLayer
}

type LayerListResult struct {
	Layers []apifs.FSLayer `json:"layers"`
}

type DeleteLayerResult struct {
	LayerID string `json:"layer_id"`
	Status  string `json:"status"`
}

type LayerMergeResult struct {
	LayerID      string `json:"layer_id"`
	Status       string `json:"status"`
	AppliedPaths int    `json:"applied_paths"`
}

func (s Service) CreateLayer(ctx context.Context, opts CreateLayerOptions) (LayerResult, error) {
	return s.drive9CreateLayer(ctx, opts)
}

func (s Service) ListLayers(ctx context.Context, opts ListLayersOptions) (LayerListResult, error) {
	return s.drive9ListLayers(ctx, opts)
}

func (s Service) ForkLayer(ctx context.Context, opts ForkLayerOptions) (LayerResult, error) {
	if err := validateLayerReference(opts.ParentLayerRef, "--parent-layer-ref"); err != nil {
		return LayerResult{}, err
	}
	return s.drive9ForkLayer(ctx, opts)
}

func (s Service) DeleteLayer(ctx context.Context, opts DeleteLayerOptions) (DeleteLayerResult, error) {
	if err := validateLayerReference(opts.LayerRef, "--layer-ref"); err != nil {
		return DeleteLayerResult{}, err
	}
	return s.drive9DeleteLayer(ctx, opts)
}

func (s Service) DescribeLayer(ctx context.Context, opts DescribeLayerOptions) (LayerResult, error) {
	if err := validateLayerReference(opts.LayerID, "--layer-ref"); err != nil {
		return LayerResult{}, err
	}
	if err := s.requireDrive9Layer(ctx, opts.Profile, false); err != nil {
		return LayerResult{}, err
	}
	return s.drive9DescribeLayer(ctx, opts)
}

func (s Service) DryRunLayerMutation(ctx context.Context, commandPath, operation, method, requestPath string, body any, profile *config.Profile, permission authz.Permission) (dryrun.Result, error) {
	if profile == nil {
		return dryrun.Result{}, apperr.New("fs.missing_profile", "config", 2, "active profile is required")
	}
	endpoint, err := s.resolveFS(profile)
	if err != nil {
		return dryrun.Result{}, err
	}
	checks := []dryrun.Check{
		{Name: "config_and_credentials", Status: "passed", Message: fmt.Sprintf("profile %q loaded", profileName(profile))},
		{Name: "permission_requirement", Status: "passed", Message: string(permission)},
		{Name: "endpoint_selection", Status: "passed", Message: fmt.Sprintf("%s %s", endpoint.Provider, endpoint.RegionCode)},
	}
	if resource := fscred.FromProfile(profile); resource.HasAPIKey {
		checks = append(checks, dryrun.Check{Name: "fs_resource_credentials", Status: "passed", Message: resource.Name})
	} else {
		return dryrun.Result{}, apperr.New("auth.missing_fs_api_key", "authentication", 3, fmt.Sprintf("authentication required: missing fs_api_key for profile %q. Create or configure a ti fs resource first.", profileName(profile)))
	}
	if err := s.requireDrive9Layer(ctx, profile, false); err != nil {
		return dryrun.Result{}, err
	}
	checks = append(checks, dryrun.Check{Name: "companion_capability", Status: "passed", Message: "filesystem layer commands"})
	return dryrun.New(
		commandPath,
		operation,
		dryrun.RequestSummary{
			Method: method,
			Path:   requestPath,
			Body:   body,
		},
		checks...,
	), nil
}

func ValidateLayerReference(value, flagName string) error {
	return validateLayerReference(value, flagName)
}

func validateLayerReference(value, flagName string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return apperr.New("fs.missing_layer_reference", "usage", 2, flagName+" is required")
	}
	if strings.HasPrefix(value, "-") {
		return apperr.New("fs.invalid_layer_reference", "usage", 2, flagName+" must not start with a dash")
	}
	if strings.ContainsAny(value, "/\\") {
		return apperr.New("fs.invalid_layer_reference", "usage", 2, fmt.Sprintf("%s must not contain path separators", flagName))
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return apperr.New("fs.invalid_layer_reference", "usage", 2, fmt.Sprintf("%s must not contain control characters", flagName))
		}
	}
	return nil
}

func parseLayerTags(values []string) (map[string]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(values))
	for _, raw := range values {
		key, value, ok := strings.Cut(raw, "=")
		if !ok {
			return nil, apperr.New("fs.invalid_layer_tag", "usage", 2, fmt.Sprintf("invalid layer tag %q; expected key=value", raw))
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return nil, apperr.New("fs.invalid_layer_tag", "usage", 2, fmt.Sprintf("invalid layer tag %q; key is empty", raw))
		}
		if _, exists := out[key]; exists {
			return nil, apperr.New("fs.duplicate_layer_tag", "usage", 2, fmt.Sprintf("duplicate layer tag %q", key))
		}
		out[key] = strings.TrimSpace(value)
	}
	return out, nil
}

// LayerMetadata validates create and fork metadata for execution and dry runs.
func LayerMetadata(values []string, rawTTL string) (map[string]string, int64, error) {
	tags, err := parseLayerTags(values)
	if err != nil {
		return nil, 0, err
	}
	ttl, err := LayerTTLSeconds(rawTTL)
	return tags, ttl, err
}

func formatLayerTags(tags map[string]string) string {
	if len(tags) == 0 {
		return ""
	}
	keys := make([]string, 0, len(tags))
	for key := range tags {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+tags[key])
	}
	return strings.Join(parts, ",")
}

func (r LayerResult) Human() string {
	lines := []string{
		"Layer ID: " + r.LayerID,
		"State: " + r.State,
		"Base root: " + r.BaseRootPath,
	}
	if r.Name != "" {
		lines = append(lines, "Name: "+r.Name)
	}
	if r.ActorID != "" {
		lines = append(lines, "Actor: "+r.ActorID)
	}
	lines = append(lines, fmt.Sprintf("Snapshot generation: %d", r.SnapGen), fmt.Sprintf("Fence: %d", r.Fence))
	if r.ParentLayerID != "" {
		lines = append(lines, "Parent layer ID: "+r.ParentLayerID)
	}
	if tags := formatLayerTags(r.Tags); tags != "" {
		lines = append(lines, "Tags: "+tags)
	}
	return strings.Join(lines, "\n")
}

func (r DeleteLayerResult) Human() string {
	return fmt.Sprintf("%s layer=%s", r.Status, r.LayerID)
}

func (r LayerListResult) Human() string {
	var out strings.Builder
	writer := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(writer, "LAYER_ID\tSTATE\tFENCE\tBASE_ROOT\tNAME\tTAGS")
	for _, layer := range r.Layers {
		_, _ = fmt.Fprintf(writer, "%s\t%s\t%d\t%s\t%s\t%s\n", layer.LayerID, layer.State, layer.Fence, layer.BaseRootPath, layer.Name, formatLayerTags(layer.Tags))
	}
	_ = writer.Flush()
	return strings.TrimRight(out.String(), "\n")
}

func (r LayerMergeResult) Human() string {
	return fmt.Sprintf("%s layer=%s applied_paths=%d", r.Status, r.LayerID, r.AppliedPaths)
}

// LayerTTLSeconds converts a layer TTL to whole seconds.
func LayerTTLSeconds(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, nil
	}
	if secs, err := strconv.ParseInt(s, 10, 64); err == nil {
		if secs < 0 {
			return 0, apperr.New("fs.invalid_layer_ttl", "usage", 2, fmt.Sprintf("invalid --ttl %q (must be >= 0)", raw))
		}
		return secs, nil
	}
	dur, err := time.ParseDuration(s)
	if err != nil || dur <= 0 || dur%time.Second != 0 {
		return 0, apperr.New("fs.invalid_layer_ttl", "usage", 2, fmt.Sprintf("invalid --ttl %q (expected whole seconds or duration such as 1h)", raw))
	}
	return int64(dur / time.Second), nil
}
