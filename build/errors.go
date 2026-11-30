package build

import "fmt"

// Stage 表示装配失败发生的阶段。
type Stage string

const (
	StageUse       Stage = "use"
	StagePrepare   Stage = "prepare"
	StageClose     Stage = "close"
	StageResolve   Stage = "resolve"
	StageDecode    Stage = "decode"
	StageValidate  Stage = "validate"
	StageDeps      Stage = "deps"
	StageConstruct Stage = "construct"
	StageTypeCheck Stage = "typecheck"
)

// Error 是装配错误，包含字段名、插件 use、实例 id 与阶段。
type Error struct {
	Field string
	Use   string
	ID    string
	Stage Stage
	Err   error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	msg := "unknown error"
	if e.Err != nil {
		msg = fmt.Sprint(e.Err)
	}
	return fmt.Sprintf("pluginkit %s: field=%q use=%q id=%q: %s", e.Stage, e.Field, e.Use, e.ID, msg)
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func assembleErr(field, use, id string, stage Stage, err error) *Error {
	return &Error{Field: field, Use: use, ID: id, Stage: stage, Err: err}
}

// ContextError reports the context state captured when Prepare returned an
// error. Nil means the context was still active (or this is another stage).
// Later cancellation during rollback does not change this snapshot.
func (e *Error) ContextError() error {
	if e == nil {
		return nil
	}
	if failure, ok := e.Err.(*prepareFailure); ok {
		return failure.contextErr
	}
	return nil
}

// Retain context provenance without changing the public Error struct layout.
type prepareFailure struct {
	err        error
	contextErr error
}

func (e *prepareFailure) Error() string { return fmt.Sprint(e.err) }
func (e *prepareFailure) Unwrap() error { return e.err }
