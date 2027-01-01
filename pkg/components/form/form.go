// Package form binds HTTP input and records field and form-level validation errors.
// Embed Form in an application form and implement Bind and Validate.
// ParseAndValidate returns an error for parsing, binding, or field validation failures.
// Message strings are plain text. Render them through html/template for escaping.
package form

import (
	"maps"
	"slices"

	"github.com/trentnix/hyperserver/pkg/components/messages"
)

// Form holds validation state and messages. Applications supply binding and validation.
type Form struct {
	isValidated bool
	messages    []messages.Message
	fieldErrors map[string][]string

	ActionURL string
}

// IsValidated specifies whether the form has been validated (but not whether any errors were found)
func (f *Form) IsValidated() bool {
	return f.isValidated
}

// SetValidated sets the form status to having been validated or not
func (f *Form) SetValidated(v bool) {
	f.isValidated = v
}

// GetFieldErrors gets the errors messages for the specified field
func (f *Form) GetFieldErrors(field string) []string {
	if f.fieldErrors == nil {
		return []string{}
	}
	return f.fieldErrors[field]
}

// GetAllFieldErrors lists messages by field name, preserving each field's message order.
func (f *Form) GetAllFieldErrors() []string {
	var all []string
	for _, field := range slices.Sorted(maps.Keys(f.fieldErrors)) {
		all = append(all, f.fieldErrors[field]...)
	}
	return all
}

// SetFieldErrors replaces field errors without changing form-level messages.
func (f *Form) SetFieldErrors(errors FieldErrors) {
	f.fieldErrors = errors
}

// HasFieldErrors returns true if the specified field has errors
func (f *Form) HasFieldErrors(field string) bool {
	return len(f.GetFieldErrors(field)) > 0
}

// HasErrorMessages returns true if the form has form-level error messages
func (f *Form) HasErrorMessages() bool {
	return len(f.GetErrorMessages()) > 0
}

// HasErrors reports whether field errors or form-level errors prevent submission.
func (f *Form) HasErrors() bool {
	if f.HasErrorMessages() {
		return true
	}
	for _, errors := range f.fieldErrors {
		if len(errors) > 0 {
			return true
		}
	}
	return false
}

// HasSuccessMessages returns true if the form has form-level success messages
func (f *Form) HasSuccessMessages() bool {
	return len(f.GetSuccessMessages()) > 0
}

// HasInfoMessages returns true if the form has form-level notifications
func (f *Form) HasInfoMessages() bool {
	return len(f.GetInfoMessages()) > 0
}

// GetErrorMessages returns the form-level error messages, excluding field errors.
func (f *Form) GetErrorMessages() []messages.Message {
	return f.getMessages(messages.MessageTypeError)
}

// GetSuccessMessages returns the form-level success messages.
func (f *Form) GetSuccessMessages() []messages.Message {
	return f.getMessages(messages.MessageTypeSuccess)
}

// GetInfoMessages returns the form-level informational messages.
func (f *Form) GetInfoMessages() []messages.Message {
	return f.getMessages(messages.MessageTypeDefault)
}

// getMessages retrieves just the messages from Form.messages that match the
// specified type
func (f *Form) getMessages(msgType messages.MessageType) []messages.Message {
	var msgs []messages.Message
	for _, m := range f.messages {
		if m.Type == string(msgType) {
			msgs = append(msgs, m)
		}
	}

	return msgs
}

// AddErrorMessage adds messages.Message instance with an error type to the Form
func (f *Form) AddErrorMessage(msg string) {
	f.addMessage(msg, messages.MessageTypeError)
}

// AddSuccessMessage adds messages.Message instance with a success type to the Form
func (f *Form) AddSuccessMessage(msg string) {
	f.addMessage(msg, messages.MessageTypeSuccess)
}

// AddMessage adds messages.Message instance with a default (non-error, non-success)
// type to the Form
func (f *Form) AddMessage(msg string) {
	f.addMessage(msg, messages.MessageTypeDefault)
}

// addMessage handles appending a message to the Form.messages slice
func (f *Form) addMessage(msg string, msgType messages.MessageType) {
	f.messages = append(f.messages, messages.NewMessage(msg, msgType))
}

// SetMessages replaces all form-level messages with formMessages.
func (f *Form) SetMessages(formMessages []messages.Message) {
	f.messages = formMessages
}
