package session

import "github.com/lablup/backend.ai/internal/domain/entity"

// AppTarget names an app of a kernel in its runtime. The runtime asks only the kernel Kernel of
// the session SessionID.
type AppTarget struct {
	Kernel    entity.KernelID
	SessionID entity.SessionID
	AppName   string
}

// AppStartRequest is what a start of an app sends to its kernel. The values may be secrets: no
// error or log of a runtime holds them.
type AppStartRequest struct {
	AppTarget
	Arguments []AppArgument
	Environ   map[string]string
}

// The codes of an AppReply that is Rejected. A runtime may also use the codes of its own.
const (
	// AppCodeKernelEnded is a kernel that ended or that the runtime does not know.
	AppCodeKernelEnded = "kernel_ended"
	// AppCodeNoEntrypoint is a kernel that was not started with the kernel entrypoint.
	AppCodeNoEntrypoint = "no_entrypoint"
	// AppCodeBadAnswer is an answer of the kernel that is too large or is not a result.
	AppCodeBadAnswer = "bad_answer"
)

// AppReply is what a runtime answers to a start or a stop of an app. The zero value is success.
// An error to try again (the runtime could not reach the kernel) is the error the call returns.
type AppReply struct {
	// Rejected means the runtime will not do the request, whatever the number of attempts. Code
	// says which kind it is.
	Rejected bool
	Code     string
	// Failed means the kernel answered that it did not start or stop the app.
	Failed bool
	// Reason is why a request is Rejected or Failed. It comes from the kernel, which its user can
	// change, so a runtime limits its length and removes its control characters.
	Reason string
}
