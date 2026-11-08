package architecture

import (
	"fmt"
	"go/ast"
)

// EventEmitIssue is a frontend event emitted around AppAPI.emit.
type EventEmitIssue struct {
	File string
	Line int
}

func (i EventEmitIssue) String() string {
	return fmt.Sprintf("%s:%d: emit frontend events through AppAPI.emit, not EventsEmit directly", i.File, i.Line)
}

// eventFunnel is the one file allowed to call the Wails emitter. Every other emit in the package
// must pass through it, or the event reaches the main window and never a detached one (ADR-024) -
// a bug that shows up only when a tab happens to be in another window.
const eventFunnel = "internal/presentation/wails/emit.go"

// CheckEventEmits reports EventsEmit calls in internal/presentation/wails outside the funnel.
func CheckEventEmits(repoRoot string) ([]EventEmitIssue, error) {
	var issues []EventEmitIssue
	err := walkGoFiles(repoRoot, "internal/presentation/wails", func(parsed parsedFile) error {
		if parsed.RelPath == eventFunnel {
			return nil
		}
		ast.Inspect(parsed.File, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "EventsEmit" {
				issues = append(issues, EventEmitIssue{File: parsed.RelPath, Line: parsed.Fset.Position(call.Pos()).Line})
			}
			return true
		})
		return nil
	})
	return issues, err
}
