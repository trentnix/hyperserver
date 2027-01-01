package writing

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

func JSON(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}

func DecodeJSON(source string, value any) error {
	decoder := json.NewDecoder(strings.NewReader(source))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("unexpected content after components")
	}
	return nil
}
