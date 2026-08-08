package llm

import (
	"encoding/json"
	"errors"
	"strings"
)

var errNoJSON = errors.New("llm: no JSON object found in model output")

// ExtractJSON достаёт первый сбалансированный JSON-объект из ответа модели.
// Бесплатные модели часто оборачивают ответ в markdown или добавляют
// вежливую преамбулу, поэтому простой Unmarshal по сырому тексту не годится.
func ExtractJSON(raw string) (json.RawMessage, error) {
	s := strings.TrimSpace(raw)

	// Снимаем markdown-ограждение, если оно есть.
	if strings.HasPrefix(s, "```") {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
		if i := strings.LastIndex(s, "```"); i >= 0 {
			s = s[:i]
		}
		s = strings.TrimSpace(s)
	}

	start := strings.IndexByte(s, '{')
	if start < 0 {
		return nil, errNoJSON
	}

	depth, inString, escaped := 0, false, false
	for i := start; i < len(s); i++ {
		ch := s[i]

		if escaped {
			escaped = false
			continue
		}
		switch {
		case ch == '\\' && inString:
			escaped = true
		case ch == '"':
			inString = !inString
		case inString:
			// внутри строки скобки не считаем
		case ch == '{':
			depth++
		case ch == '}':
			depth--
			if depth == 0 {
				candidate := json.RawMessage(s[start : i+1])
				if !json.Valid(candidate) {
					return nil, errNoJSON
				}
				return candidate, nil
			}
		}
	}
	return nil, errNoJSON
}
