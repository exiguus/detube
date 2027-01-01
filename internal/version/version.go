// Package version defines the application identity shared by the generated
// website's meta generator tag and the HTTP status endpoint.
package version

// Module is the go.mod module path, used for the project URL.
const Module = "github.com/exiguus/detube"

// Name is the application name, the last element of Module.
const Name = "detube"

const Version = "0.2"

// Generator is the content of the generated website's meta generator tag.
const Generator = Name + "/" + Version
