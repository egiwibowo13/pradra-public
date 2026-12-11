package plugin

import (
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// validateVersion checks an AddVersionInput at registration: the image must be
// digest-pinned (a mutable tag is refused — Everything Versioned), the manifest
// must be internally consistent with the plugin's type, and the interface
// version must be one the platform currently supports (N/N-1).
//
// pluginType is the owning plugin's type; the manifest's own type field must
// match it (a manifest cannot re-declare itself into a different extension
// point). This runs before any smoke invocation.
func validateVersion(pluginType Type, in *AddVersionInput) error {
	if in.ImageDigest == "" {
		return domerr.NewWithDetails(domerr.CodeInvalidInput,
			"image_digest is required: a plugin image must be pinned by content digest",
			domerr.Detail{Field: "image_digest", Issue: "required"})
	}
	if !digestRe.MatchString(in.ImageDigest) {
		return domerr.NewWithDetails(domerr.CodeInvalidInput,
			"image must be pinned by a sha256 content digest, not a mutable tag",
			domerr.Detail{Field: "image_digest", Issue: "must match sha256:<64 hex>"})
	}
	if in.ImageRef == "" {
		// The human ref is informational, but demand it so the registry row is
		// legible (a digest alone tells an operator nothing about the source).
		return domerr.NewWithDetails(domerr.CodeInvalidInput,
			"image_ref is required (the repository the digest came from)",
			domerr.Detail{Field: "image_ref", Issue: "required"})
	}
	if in.InterfaceVersion == "" {
		return domerr.NewWithDetails(domerr.CodeInvalidInput,
			"interface_version is required",
			domerr.Detail{Field: "interface_version", Issue: "required"})
	}
	if !supportsInterface(pluginType, in.InterfaceVersion) {
		return domerr.NewWithDetails(domerr.CodeInvalidInput,
			"unsupported interface version for this plugin type",
			domerr.Detail{Field: "interface_version",
				Issue: "must be one of " + join(SupportedInterfaces(pluginType))})
	}
	return validateManifest(pluginType, in.InterfaceVersion, in.Manifest)
}

// validateManifest checks manifest self-consistency. The manifest's declared
// type/interface must agree with the version being registered (an image cannot
// claim to be a different plugin type than the plugin it is registered under),
// it must declare an entrypoint, and its resource envelope must be sane.
func validateManifest(pluginType Type, iface string, m Manifest) error {
	// An empty manifest.Type is tolerated and filled from the plugin; a
	// mismatching one is a hard error (the image thinks it is something else).
	if m.Type != "" && m.Type != pluginType {
		return domerr.NewWithDetails(domerr.CodeInvalidInput,
			"manifest type does not match the plugin",
			domerr.Detail{Field: "manifest.type",
				Issue: "declares " + string(m.Type) + " but plugin is " + string(pluginType)})
	}
	if m.InterfaceVersion != "" && m.InterfaceVersion != iface {
		return domerr.NewWithDetails(domerr.CodeInvalidInput,
			"manifest interface_version does not match the registration",
			domerr.Detail{Field: "manifest.interface_version",
				Issue: "declares " + m.InterfaceVersion + " but registration is " + iface})
	}
	if len(m.Entrypoint) == 0 {
		return domerr.NewWithDetails(domerr.CodeInvalidInput,
			"manifest must declare an entrypoint",
			domerr.Detail{Field: "manifest.entrypoint", Issue: "must be a non-empty command"})
	}
	if m.Resources.WallTimeSecMax < 0 {
		return domerr.NewWithDetails(domerr.CodeInvalidInput,
			"wall_time_sec_max must be >= 0",
			domerr.Detail{Field: "manifest.resources.wall_time_sec_max", Issue: "must be >= 0"})
	}
	// Egress is only meaningful for connectors; other types run with egress
	// denied outright, so a declared egress on them is a manifest mistake.
	if pluginType != TypeConnector && len(m.Egress) > 0 {
		return domerr.NewWithDetails(domerr.CodeInvalidInput,
			"only connector plugins may declare network egress",
			domerr.Detail{Field: "manifest.egress",
				Issue: "not permitted for " + string(pluginType) + " plugins"})
	}
	return nil
}

func join(ss []string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += ", "
		}
		out += s
	}
	return out
}
