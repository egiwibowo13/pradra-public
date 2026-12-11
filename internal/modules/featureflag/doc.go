// Package featureflag implements per-organization feature flags (P-120): the
// shared "ship behind a flag, enable per org once proven" substrate every
// future enhancement (P-121 onward) gates behind, so no enhancement rolls its
// own gating.
//
// A platform-global catalog (feature_flags) defines each flag, its type
// (boolean or config JSON), and its default. Defaults are OFF. Per-org overrides
// (org_feature_flags) turn a flag on (or set its config) for one organization.
// The single read path other modules use is Service.Enabled(ctx, orgID, key),
// backed by a short-TTL cache invalidated on every override change so a flip is
// effective without a restart.
//
// See docs/future/README.md and plans/P-120-org-feature-flags.md.
package featureflag
