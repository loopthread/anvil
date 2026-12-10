package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
)

// callRequest is one frontend call: InstanceService.ListInstances() becomes
// {"service":"InstanceService","method":"ListInstances","args":[]}.
type callRequest struct {
	Service string            `json:"service"`
	Method  string            `json:"method"`
	Args    []json.RawMessage `json:"args"`
}

type callResponse struct {
	Result []any `json:"result"`
}

var errorType = reflect.TypeOf((*error)(nil)).Elem()

// handleCall dispatches a call to a method of a registered service.
func (s *Server) handleCall(w http.ResponseWriter, r *http.Request) {
	var req callRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	results, err := s.call(req.Service, req.Method, req.Args)
	if err != nil {
		status := http.StatusInternalServerError
		if isCallerError(err) {
			status = http.StatusBadRequest
		}
		writeJSONError(w, status, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(callResponse{Result: results})
}

// callerError marks mistakes in the request itself (unknown service or method,
// wrong arguments) as opposed to errors returned by the service.
type callerError struct{ err error }

func (e callerError) Error() string { return e.err.Error() }
func (e callerError) Unwrap() error { return e.err }

func isCallerError(err error) bool {
	var ce callerError
	return errors.As(err, &ce)
}

func callerf(format string, args ...any) error {
	return callerError{err: fmt.Errorf(format, args...)}
}

// call invokes one service method and returns its non-error results. A method
// returning (T, bool, error) yields [T, bool], matching the Wails bindings.
func (s *Server) call(service, method string, rawArgs []json.RawMessage) (results []any, err error) {
	svc, ok := s.services[service]
	if !ok {
		return nil, callerf("unknown service %q", service)
	}
	// Fail closed: a method must be on the allowlist as well as exported.
	// Both refusals say the same thing so the response does not reveal which
	// methods exist.
	if !s.allowed[service][method] {
		return nil, callerf("unknown method %s.%s", service, method)
	}
	m := reflect.ValueOf(svc).MethodByName(method)
	if !m.IsValid() {
		return nil, callerf("unknown method %s.%s", service, method)
	}
	t := m.Type()
	if t.IsVariadic() {
		return nil, callerf("method %s.%s cannot be called", service, method)
	}
	if t.NumIn() != len(rawArgs) {
		return nil, callerf("%s.%s expects %d arguments, got %d", service, method, t.NumIn(), len(rawArgs))
	}
	args := make([]reflect.Value, len(rawArgs))
	for i, raw := range rawArgs {
		arg := reflect.New(t.In(i))
		if err := json.Unmarshal(raw, arg.Interface()); err != nil {
			return nil, callerf("argument %d of %s.%s: %v", i+1, service, method, err)
		}
		args[i] = arg.Elem()
	}

	// A misbehaving service must not take the whole server down.
	defer func() {
		if p := recover(); p != nil {
			results, err = nil, fmt.Errorf("%s.%s panicked: %v", service, method, p)
		}
	}()
	out := m.Call(args)

	results = make([]any, 0, len(out))
	for _, v := range out {
		if v.Type().Implements(errorType) {
			if !v.IsNil() {
				return nil, v.Interface().(error)
			}
			continue
		}
		results = append(results, v.Interface())
	}
	return results, nil
}
