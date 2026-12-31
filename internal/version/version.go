// Package version defines the application identity once, shared by the
// generated website's meta generator tag (internal/sitegen) and the HTTP
// status endpoint (internal/handler). The go.mod module path carries no
// application version and local builds report "(devel)" in their build
// info, so these constants are the single source of truth: bump Version
// when cutting a release and keep Module in sync with go.mod.
package version

// Module is the go.mod module path, used for the project URL.
const Module = "github.com/exiguus/detube"

// Name is the application name, the last element of Module.
const Name = "detube"

// Version is the application version.
const Version = "0.1"

// Generator is the content of the generated website's meta generator tag.
const Generator = Name + "/" + Version
