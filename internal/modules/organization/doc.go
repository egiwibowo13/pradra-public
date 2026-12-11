// Package organization implements the organization module: the tenant root
// entity, its configuration (JSON settings), and lifecycle (provisioned →
// active ↔ suspended → deleted). P-010 delivers the repository (pgx), service
// layer with business validation, and HTTP handlers under /api/v1/organizations.
//
// See docs/18-organization.md and plans/P-010-organization-module.md.
package organization
