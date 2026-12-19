// Package render resolves NFO-backed template expressions and their documented
// computed aliases. It performs no discovery, cleanup, or filesystem writes.
package render

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"rename-tool/internal/nfo"
)

// Values supplies the NFO documents available to a template. Documents is keyed
// by root context (movie, tvshow, episodedetails, or musicvideo). Media
// identifies the current NFO for stream shortcuts.
type Values struct {
	Documents      map[string]*nfo.Document
	Media          *nfo.Document
	ExistingFolder string
	// FolderValue, when set, is the final cleaned folder basename that the
	// folder alias resolves to instead of rendering the folder template raw.
	FolderValue string
}

type pathSegment struct {
	name      string
	index     int
	indexed   bool
	attribute bool
}

type formatterKind int

const (
	formatString formatterKind = iota
	formatInteger
	formatFloat
)

type formatter struct {
	source string
	kind   formatterKind
}

type expression struct {
	path      []pathSegment
	formatter *formatter
}

type templatePart struct {
	literal    string
	expression *expression
}

// Render evaluates a non-folder template. folderTemplate supplies the computed
// folder alias; when it is blank, ExistingFolder is used instead.
func Render(templateText, folderTemplate string, values Values) (string, error) {
	return render(templateText, folderTemplate, values, false)
}

// RenderFolder evaluates a title-folder template. The folder alias is rejected
// at this level to prevent recursion. A blank template resolves to the existing
// basename for use as the computed alias; operation selection remains a planner
// responsibility.
func RenderFolder(templateText string, values Values) (string, error) {
	if templateText == "" {
		if strings.TrimSpace(values.ExistingFolder) == "" {
			return "", fmt.Errorf("render folder: existing folder is empty")
		}
		return values.ExistingFolder, nil
	}
	return render(templateText, templateText, values, true)
}

type parsedTemplate struct {
	parts []templatePart
	err   error
}

var templateCache sync.Map // map[string]parsedTemplate

func parseTemplateCached(text string) ([]templatePart, error) {
	if cached, ok := templateCache.Load(text); ok {
		parsed := cached.(parsedTemplate)
		return parsed.parts, parsed.err
	}
	parts, err := parseTemplate(text)
	templateCache.Store(text, parsedTemplate{parts: parts, err: err})
	return parts, err
}

// UsesFolderAlias reports whether the template references the folder alias in
// any parser-accepted form, including whitespace-padded expressions.
func UsesFolderAlias(templateText string) bool {
	parts, err := parseTemplateCached(templateText)
	if err != nil {
		return false
	}
	for _, part := range parts {
		if part.expression == nil {
			continue
		}
		path := part.expression.path
		if len(path) == 1 && path[0].name == "folder" && !path[0].indexed && !path[0].attribute {
			return true
		}
	}
	return false
}

// UsesStreamShortcut reports whether the template references a stream shortcut
// (video, audio, or subtitle) in any parser-accepted form.
func UsesStreamShortcut(templateText string) bool {
	parts, err := parseTemplateCached(templateText)
	if err != nil {
		return false
	}
	for _, part := range parts {
		if part.expression == nil || len(part.expression.path) == 0 {
			continue
		}
		first := part.expression.path[0]
		if !first.attribute && isStreamShortcut(first.name) {
			return true
		}
	}
	return false
}

func render(templateText, folderTemplate string, values Values, inFolder bool) (string, error) {
	parts, err := parseTemplateCached(templateText)
	if err != nil {
		return "", fmt.Errorf("parse template: %w", err)
	}
	var output strings.Builder
	output.Grow(len(templateText))
	for _, part := range parts {
		if part.expression == nil {
			output.WriteString(part.literal)
			continue
		}
		value, err := resolve(part.expression.path, folderTemplate, values, inFolder)
		if err != nil {
			return "", fmt.Errorf("resolve template path %q: %w", formatPath(part.expression.path), err)
		}
		if strings.TrimSpace(value) == "" {
			return "", fmt.Errorf("resolve template path %q: value is empty", formatPath(part.expression.path))
		}
		if part.expression.formatter != nil {
			value, err = part.expression.formatter.apply(value)
			if err != nil {
				return "", fmt.Errorf("format template path %q: %w", formatPath(part.expression.path), err)
			}
		}
		output.WriteString(value)
	}
	return output.String(), nil
}

func resolve(path []pathSegment, folderTemplate string, values Values, inFolder bool) (string, error) {
	if len(path) == 1 && !path[0].indexed && !path[0].attribute {
		switch path[0].name {
		case "folder":
			if inFolder {
				return "", fmt.Errorf("recursive folder alias")
			}
			if values.FolderValue != "" {
				return values.FolderValue, nil
			}
			return RenderFolder(folderTemplate, values)
		case "year":
			return resolveYear(values)
		case "season", "episode":
			return resolveEpisodeNumber(path[0].name, values)
		}
	}
	return resolveDocumentPath(path, values)
}

func resolveYear(values Values) (string, error) {
	movie := documentNamed("movie", values)
	show := documentNamed("tvshow", values)
	if movie != nil && show != nil {
		return "", fmt.Errorf("year alias has both movie and tvshow contexts")
	}
	if movie != nil {
		return resolveDocumentPath(mustParsePath("movie.year"), values)
	}
	if show != nil {
		return resolveDocumentPath(mustParsePath("tvshow.year"), values)
	}
	return "", fmt.Errorf("year alias requires a movie or tvshow context")
}

func resolveEpisodeNumber(name string, values Values) (string, error) {
	if documentNamed("episodedetails", values) == nil {
		return "", fmt.Errorf("%s alias requires an episodedetails context", name)
	}
	value, err := resolveDocumentPath(mustParsePath("episodedetails."+name), values)
	if err != nil {
		return "", err
	}
	if _, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64); err != nil {
		return "", fmt.Errorf("%s alias is not a signed int64", name)
	}
	return value, nil
}

func resolveDocumentPath(path []pathSegment, values Values) (string, error) {
	if len(path) == 0 {
		return "", fmt.Errorf("empty path")
	}
	rootSegment := path[0]
	if isStreamShortcut(rootSegment.name) {
		return resolveStreamPath(path, values)
	}
	if rootSegment.attribute {
		return "", fmt.Errorf("path cannot start with an attribute")
	}
	if rootSegment.indexed {
		return "", fmt.Errorf("document root %q cannot be indexed", rootSegment.name)
	}
	doc := documentNamed(rootSegment.name, values)
	if doc == nil || doc.Root() == nil {
		return "", fmt.Errorf("document context %q is unavailable", rootSegment.name)
	}
	current := []*nfo.Element{doc.Root()}
	for i, segment := range path[1:] {
		if segment.attribute {
			if i != len(path)-2 {
				return "", fmt.Errorf("attribute must be the final path segment")
			}
			if len(current) != 1 {
				return "", fmt.Errorf("attribute parent is ambiguous")
			}
			value, ok := current[0].Attribute(segment.name)
			if !ok {
				return "", fmt.Errorf("attribute %q is missing", segment.name)
			}
			return value, nil
		}
		var matches []*nfo.Element
		for _, parent := range current {
			matches = append(matches, parent.ChildrenNamed(segment.name)...)
		}
		selected, err := selectOne(matches, segment, false)
		if err != nil {
			return "", err
		}
		current = []*nfo.Element{selected}
	}
	if len(current) != 1 {
		return "", fmt.Errorf("path does not select one scalar element")
	}
	return current[0].ScalarText()
}

func resolveStreamPath(path []pathSegment, values Values) (string, error) {
	if values.Media == nil || values.Media.Root() == nil {
		return "", fmt.Errorf("stream shortcut requires a current media NFO")
	}
	if _, exists, err := values.Media.FileInfo(); err != nil || !exists {
		return "", fmt.Errorf("stream shortcut requires exactly one fileinfo element")
	}
	details, exists, err := values.Media.StreamDetails()
	if err != nil || !exists {
		return "", fmt.Errorf("stream shortcut requires exactly one streamdetails element")
	}
	streams := details.ChildrenNamed(path[0].name)
	first, err := selectOne(streams, path[0], true)
	if err != nil {
		return "", err
	}
	current := []*nfo.Element{first}
	for i, segment := range path[1:] {
		if segment.attribute {
			if i != len(path)-2 {
				return "", fmt.Errorf("attribute must be the final path segment")
			}
			value, ok := current[0].Attribute(segment.name)
			if !ok {
				return "", fmt.Errorf("stream attribute %q is missing", segment.name)
			}
			return value, nil
		}
		var matches []*nfo.Element
		for _, parent := range current {
			matches = append(matches, parent.ChildrenNamed(segment.name)...)
		}
		selected, err := selectOne(matches, segment, false)
		if err != nil {
			return "", err
		}
		current = []*nfo.Element{selected}
	}
	return current[0].ScalarText()
}

func selectOne(elements []*nfo.Element, segment pathSegment, firstByDefault bool) (*nfo.Element, error) {
	if segment.indexed {
		if segment.index < 0 {
			return nil, fmt.Errorf("negative index %d is invalid for %q", segment.index, segment.name)
		}
		if segment.index >= len(elements) {
			return nil, fmt.Errorf("index %d is out of range for %q", segment.index, segment.name)
		}
		return elements[segment.index], nil
	}
	if len(elements) == 0 {
		return nil, fmt.Errorf("element %q is missing", segment.name)
	}
	if firstByDefault {
		return elements[0], nil
	}
	if len(elements) != 1 {
		return nil, fmt.Errorf("element %q is repeated and requires an index", segment.name)
	}
	return elements[0], nil
}

func documentNamed(name string, values Values) *nfo.Document {
	if doc := values.Documents[name]; doc != nil {
		return doc
	}
	if values.Media != nil && values.Media.Root() != nil && values.Media.Root().Name.Local == name {
		return values.Media
	}
	return nil
}

func isStreamShortcut(name string) bool {
	return name == "video" || name == "audio" || name == "subtitle"
}

func parseTemplate(text string) ([]templatePart, error) {
	var parts []templatePart
	for len(text) != 0 {
		start := strings.Index(text, "${")
		if start < 0 {
			parts = append(parts, templatePart{literal: text})
			break
		}
		if start != 0 {
			parts = append(parts, templatePart{literal: text[:start]})
			text = text[start:]
		}
		end, err := expressionEnd(text)
		if err != nil {
			return nil, err
		}
		expr, err := parseExpression(text[2:end])
		if err != nil {
			return nil, err
		}
		parts = append(parts, templatePart{expression: expr})
		text = text[end+1:]
	}
	return parts, nil
}

func expressionEnd(text string) (int, error) {
	quoted := false
	escaped := false
	for i := 2; i < len(text); i++ {
		character := text[i]
		if escaped {
			escaped = false
			continue
		}
		if quoted && character == '\\' {
			escaped = true
			continue
		}
		if character == '"' {
			quoted = !quoted
			continue
		}
		if character == '}' && !quoted {
			return i, nil
		}
	}
	return 0, fmt.Errorf("unterminated template expression")
}

func parseExpression(body string) (*expression, error) {
	pathText := strings.TrimSpace(body)
	formatText := ""
	if before, after, found := strings.Cut(body, ","); found {
		pathText = strings.TrimSpace(before)
		formatText = strings.TrimSpace(after)
	}
	path, err := parsePath(pathText)
	if err != nil {
		return nil, err
	}
	expr := &expression{path: path}
	if formatText != "" || strings.Contains(body, ",") {
		unquoted, err := strconv.Unquote(formatText)
		if err != nil {
			return nil, fmt.Errorf("formatter must be one quoted Go string: %w", err)
		}
		compiled, err := parseFormatter(unquoted)
		if err != nil {
			return nil, err
		}
		expr.formatter = compiled
	}
	return expr, nil
}

func parsePath(path string) ([]pathSegment, error) {
	if path == "" {
		return nil, fmt.Errorf("template path is empty")
	}
	rawSegments := strings.Split(path, ".")
	segments := make([]pathSegment, 0, len(rawSegments))
	for i, raw := range rawSegments {
		if raw == "" {
			return nil, fmt.Errorf("template path %q contains an empty segment", path)
		}
		segment := pathSegment{}
		if strings.HasPrefix(raw, "@") {
			if i != len(rawSegments)-1 || len(raw) == 1 {
				return nil, fmt.Errorf("attribute %q must be a named final segment", raw)
			}
			segment.name = raw[1:]
			segment.attribute = true
		} else {
			name := raw
			if bracket := strings.IndexByte(raw, '['); bracket >= 0 {
				name = raw[:bracket]
				indexText := raw[bracket+1:]
				if name == "" || len(indexText) < 2 || indexText[len(indexText)-1] != ']' {
					return nil, fmt.Errorf("malformed indexed path segment %q", raw)
				}
				indexText = indexText[:len(indexText)-1]
				if indexText == "" || strings.ContainsAny(indexText, "[]") {
					return nil, fmt.Errorf("malformed index in path segment %q", raw)
				}
				index, err := strconv.ParseInt(indexText, 10, 0)
				if err != nil {
					return nil, fmt.Errorf("invalid index in path segment %q: %w", raw, err)
				}
				if index < 0 {
					return nil, fmt.Errorf("invalid negative index in path segment %q", raw)
				}
				segment.index = int(index)
				segment.indexed = true
			}
			if name == "" || strings.ContainsAny(name, "@]{}\"',") {
				return nil, fmt.Errorf("invalid path segment %q", raw)
			}
			segment.name = name
		}
		if strings.ContainsAny(segment.name, "[]{}\"',") || strings.IndexFunc(segment.name, func(r rune) bool { return r == ' ' || r == '\t' || r == '\r' || r == '\n' }) >= 0 {
			return nil, fmt.Errorf("invalid path segment %q", raw)
		}
		segments = append(segments, segment)
	}
	return segments, nil
}

func parseFormatter(source string) (*formatter, error) {
	var selected *formatter
	for i := 0; i < len(source); {
		if source[i] != '%' {
			i++
			continue
		}
		directive, err := scanDirective(source, i)
		if err != nil {
			return nil, err
		}
		i = directive.next
		if directive.literal {
			continue
		}
		if selected != nil {
			return nil, fmt.Errorf("formatter %q contains more than one directive", source)
		}
		selected = &formatter{source: source, kind: directive.kind}
	}
	if selected == nil {
		return nil, fmt.Errorf("formatter %q contains no directive", source)
	}
	return selected, nil
}

type scannedDirective struct {
	next    int
	kind    formatterKind
	literal bool
}

func scanDirective(source string, percent int) (scannedDirective, error) {
	directive := scannedDirective{}
	i := percent + 1
	if i < len(source) && source[i] == '%' {
		directive.next = i + 1
		directive.literal = true
		return directive, nil
	}
	for i < len(source) && strings.ContainsRune("+#- 0", rune(source[i])) {
		i++
	}
	if i < len(source) && (source[i] == '*' || source[i] == '[') {
		return directive, fmt.Errorf("formatter %q uses unsupported dynamic width or argument indexing", source)
	}
	var err error
	i, err = scanDirectiveNumber(source, i, "width")
	if err != nil {
		return directive, err
	}
	if i < len(source) && source[i] == '.' {
		i++
		if i < len(source) && (source[i] == '*' || source[i] == '[') {
			return directive, fmt.Errorf("formatter %q uses unsupported dynamic precision or argument indexing", source)
		}
		precisionStart := i
		i, err = scanDirectiveNumber(source, i, "precision")
		if err != nil {
			return directive, err
		}
		if i == precisionStart {
			return directive, fmt.Errorf("formatter %q has an empty precision", source)
		}
	}
	if i >= len(source) {
		return directive, fmt.Errorf("formatter %q has an incomplete directive", source)
	}
	kind, ok := verbKind(source[i])
	if !ok {
		return directive, fmt.Errorf("formatter %q has unsupported verb %q", source, source[i])
	}
	directive.next = i + 1
	directive.kind = kind
	return directive, nil
}

const maxFormatterNumber = 1024

func scanDirectiveNumber(source string, start int, name string) (int, error) {
	end := start
	for end < len(source) && source[end] >= '0' && source[end] <= '9' {
		end++
	}
	if end > start {
		value, err := strconv.ParseUint(source[start:end], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("formatter %q has invalid %s: %w", source, name, err)
		}
		if value > maxFormatterNumber {
			return 0, fmt.Errorf("formatter %q %s %d exceeds maximum %d", source, name, value, maxFormatterNumber)
		}
	}
	return end, nil
}

func verbKind(verb byte) (formatterKind, bool) {
	switch verb {
	case 's', 'q':
		return formatString, true
	case 'b', 'c', 'd', 'o', 'O', 'x', 'X', 'U':
		return formatInteger, true
	case 'e', 'E', 'f', 'F', 'g', 'G':
		return formatFloat, true
	default:
		return formatString, false
	}
}

func (f *formatter) apply(value string) (string, error) {
	var typed any
	switch f.kind {
	case formatString:
		typed = value
	case formatInteger:
		parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return "", fmt.Errorf("value is not a signed int64: %w", err)
		}
		typed = parsed
	case formatFloat:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil {
			return "", fmt.Errorf("value is not a float64: %w", err)
		}
		typed = parsed
	default:
		return "", fmt.Errorf("unknown formatter type")
	}
	formatted := fmt.Sprintf(f.source, typed)
	if hasFmtErrorMarker(formatted) {
		return "", fmt.Errorf("formatter produced a Go fmt error marker")
	}
	return formatted, nil
}

func hasFmtErrorMarker(value string) bool {
	for searchFrom := 0; searchFrom < len(value); {
		relative := strings.Index(value[searchFrom:], "%!")
		if relative < 0 {
			return false
		}
		start := searchFrom + relative
		if start+2 < len(value) && value[start+2] == '(' {
			return true
		}
		if start+3 < len(value) && value[start+3] == '(' {
			return true
		}
		searchFrom = start + 2
	}
	return false
}

func formatPath(path []pathSegment) string {
	var formatted strings.Builder
	for i, segment := range path {
		if i != 0 {
			formatted.WriteByte('.')
		}
		if segment.attribute {
			formatted.WriteByte('@')
		}
		formatted.WriteString(segment.name)
		if segment.indexed {
			formatted.WriteByte('[')
			formatted.WriteString(strconv.Itoa(segment.index))
			formatted.WriteByte(']')
		}
	}
	return formatted.String()
}

func mustParsePath(path string) []pathSegment {
	parsed, err := parsePath(path)
	if err != nil {
		panic(err)
	}
	return parsed
}
