package loom

// Code identifies a kind of problem. Codes are stable: CI scripts and MCP
// clients may match on them, so never rename or reuse one.
type Code string

const (
	// Scanning
	CodeInvalidRoot     Code = "invalid-root"
	CodeReadFailed      Code = "read-failed"
	CodeDirUnreadable   Code = "dir-unreadable"
	CodeNoFiles         Code = "no-files"
	CodeIgnorePattern   Code = "ignore-pattern"
	CodeEmptyFile       Code = "empty-file"
	CodeYAMLSyntax      Code = "yaml-syntax"
	CodeUnknownField    Code = "unknown-field"
	CodeWrongType       Code = "wrong-type"
	CodeWrongVersion    Code = "wrong-version"
	CodeNoEntities      Code = "no-entities"
	CodeMissingID       Code = "missing-id"
	CodeMissingKind     Code = "missing-kind"
	CodeUnknownKind     Code = "unknown-kind"
	CodeInvalidID       Code = "invalid-id"
	CodeInvalidDeploy   Code = "invalid-deploy"
	CodeDuplicateTag    Code = "duplicate-tag"
	CodeFieldNotAllowed Code = "field-not-allowed"
	CodeInvalidMode     Code = "invalid-mode"
	CodeDuplicateID     Code = "duplicate-id"

	// Links
	CodeMissingLinkType  Code = "missing-link-type"
	CodeUnknownLinkType  Code = "unknown-link-type"
	CodeMissingTarget    Code = "missing-target"
	CodeLinkNotAllowed   Code = "link-not-allowed"
	CodeInvalidEndpoint  Code = "invalid-endpoint"
	CodeInvalidAccess    Code = "invalid-access"
	CodeInvalidDB        Code = "invalid-db"
	CodeDuplicateLink    Code = "duplicate-link"
	CodeInvalidEnv       Code = "invalid-env"
	CodeEnvTargetMissing Code = "env-target-missing"
	CodeWrongTargetKind  Code = "wrong-target-kind"
	CodeDanglingLink     Code = "dangling-link"
	CodeDanglingConflict Code = "dangling-kind-conflict"
	CodeInvalidName      Code = "invalid-name"
	CodeMissingDirection Code = "missing-direction"
	CodeInvalidPublish   Code = "invalid-publish"
	CodeInvalidConsume   Code = "invalid-consume"
)

// AllCodes lists every code, for documentation checks. Add new codes here too.
var AllCodes = []Code{
	CodeInvalidRoot, CodeReadFailed, CodeDirUnreadable, CodeNoFiles, CodeIgnorePattern,
	CodeEmptyFile, CodeYAMLSyntax, CodeUnknownField, CodeWrongType, CodeWrongVersion,
	CodeNoEntities, CodeMissingID, CodeMissingKind, CodeUnknownKind, CodeInvalidID,
	CodeInvalidDeploy, CodeDuplicateTag, CodeFieldNotAllowed, CodeInvalidMode, CodeDuplicateID,
	CodeMissingLinkType, CodeUnknownLinkType, CodeMissingTarget, CodeLinkNotAllowed,
	CodeInvalidEndpoint, CodeInvalidAccess, CodeInvalidDB, CodeDuplicateLink, CodeInvalidEnv,
	CodeEnvTargetMissing, CodeWrongTargetKind, CodeDanglingLink, CodeDanglingConflict,
	CodeInvalidName, CodeMissingDirection, CodeInvalidPublish, CodeInvalidConsume,
}
