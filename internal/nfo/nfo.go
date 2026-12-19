// Package nfo parses generic NFO XML and surgically updates its Kodi
// streamdetails cache without re-serializing unrelated XML.
package nfo

import (
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"rename-tool/internal/fsstate"
)

// Element is the generic element view used by field resolution. Text contains
// only direct character data; Children contains direct child elements in source
// order. Unexported source offsets let Document perform byte-range edits.
type Element struct {
	Name     xml.Name
	Attr     []xml.Attr
	Children []*Element
	Text     string

	start       int
	end         int
	closeStart  int
	selfClosing bool
}

// ChildrenNamed returns direct child elements with the requested local name.
func (e *Element) ChildrenNamed(name string) []*Element {
	var matches []*Element
	for _, child := range e.Children {
		if child.Name.Local == name {
			matches = append(matches, child)
		}
	}
	return matches
}

// Attribute returns a direct attribute by its local name.
func (e *Element) Attribute(name string) (string, bool) {
	for _, attr := range e.Attr {
		if attr.Name.Local == name {
			return attr.Value, true
		}
	}
	return "", false
}

// ScalarText returns direct character data for an element with no child
// elements. Mixed or nested element content is not a scalar template value.
func (e *Element) ScalarText() (string, error) {
	if len(e.Children) != 0 {
		return "", fmt.Errorf("element %q is not a scalar", e.Name.Local)
	}
	return e.Text, nil
}

type sourceState struct {
	path   string
	digest [sha256.Size]byte
	info   os.FileInfo
}

// Document retains the current XML bytes and a generic root-element view.
// Documents returned by ReadFile also retain source identity, metadata, and a
// source-content digest for safe atomic saves.
type Document struct {
	data   []byte
	root   *Element
	source *sourceState
}

// Root returns the document's single root element.
func (d *Document) Root() *Element {
	return d.root
}

// Bytes returns a copy of the current XML representation.
func (d *Document) Bytes() []byte {
	return bytes.Clone(d.data)
}

// Parse reads one generic XML document. Comments, directives, processing
// instructions, attributes, and all unrelated source bytes remain available for
// lossless-enough surgical edits even though they are not exposed as tree nodes.
func Parse(data []byte) (*Document, error) {
	const utf8BOM = "\xef\xbb\xbf"
	input := data
	sourceOffset := 0
	if bytes.HasPrefix(data, []byte(utf8BOM)) {
		input = data[len(utf8BOM):]
		sourceOffset = len(utf8BOM)
	}
	decoder := xml.NewDecoder(bytes.NewReader(input))
	doc := &Document{data: bytes.Clone(data)}
	var stack []*Element

	for {
		tokenStart := sourceOffset + int(decoder.InputOffset())
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse XML: %w", err)
		}
		switch value := token.(type) {
		case xml.StartElement:
			tokenEnd := sourceOffset + int(decoder.InputOffset())
			element := &Element{
				Name:        value.Name,
				Attr:        append([]xml.Attr(nil), value.Attr...),
				start:       tokenStart,
				end:         tokenEnd,
				selfClosing: sourceIsSelfClosing(data[tokenStart:tokenEnd]),
			}
			if len(stack) == 0 {
				if doc.root != nil {
					return nil, fmt.Errorf("parse XML: multiple root elements")
				}
				doc.root = element
			} else {
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, element)
			}
			stack = append(stack, element)
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, fmt.Errorf("parse XML: unexpected closing element %q", value.Name.Local)
			}
			element := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if element.selfClosing {
				element.closeStart = element.end
			} else {
				element.closeStart = tokenStart
				element.end = sourceOffset + int(decoder.InputOffset())
			}
		case xml.CharData:
			if len(stack) != 0 {
				stack[len(stack)-1].Text += string(value)
			} else if strings.TrimSpace(string(value)) != "" {
				return nil, fmt.Errorf("parse XML: character data outside root element")
			}
		}
	}
	if doc.root == nil {
		return nil, fmt.Errorf("parse XML: missing root element")
	}
	if len(stack) != 0 {
		return nil, fmt.Errorf("parse XML: unclosed root element")
	}
	return doc, nil
}

// ReadFile reads and parses one regular NFO without modifying it. It retains
// the source identity, metadata, and bytes so SaveAtomic can reject later edits.
func ReadFile(path string) (*Document, error) {
	before, err := fsstate.RegularFile(path)
	if err != nil {
		return nil, fmt.Errorf("inspect NFO %s: %w", path, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read NFO %s: %w", path, err)
	}
	after, err := fsstate.RegularFile(path)
	if err != nil {
		return nil, fmt.Errorf("reinspect NFO %s: %w", path, err)
	}
	if !fsstate.Same(before, after) {
		return nil, fmt.Errorf("read NFO %s: source changed while reading", path)
	}
	doc, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("parse NFO %s: %w", path, err)
	}
	doc.source = &sourceState{
		path:   filepath.Clean(path),
		digest: sha256.Sum256(data),
		info:   after,
	}
	return doc, nil
}

// FileInfo returns the root's single fileinfo element when present.
func (d *Document) FileInfo() (*Element, bool, error) {
	if d == nil || d.root == nil {
		return nil, false, fmt.Errorf("missing XML document")
	}
	return fileInfoElement(d.root)
}

func fileInfoElement(root *Element) (*Element, bool, error) {
	fileinfos := root.ChildrenNamed("fileinfo")
	if len(fileinfos) > 1 {
		return nil, false, fmt.Errorf("root has %d fileinfo elements", len(fileinfos))
	}
	if len(fileinfos) == 0 {
		return nil, false, nil
	}
	return fileinfos[0], true, nil
}

// StreamDetails returns the root's single streamdetails element below its
// single fileinfo element when present.
func (d *Document) StreamDetails() (*Element, bool, error) {
	fileinfo, exists, err := d.FileInfo()
	if err != nil || !exists {
		return nil, false, err
	}
	return streamDetailsElement(fileinfo)
}

func streamDetailsElement(fileinfo *Element) (*Element, bool, error) {
	details := fileinfo.ChildrenNamed("streamdetails")
	if len(details) > 1 {
		return nil, false, fmt.Errorf("fileinfo has %d streamdetails elements", len(details))
	}
	if len(details) == 0 {
		return nil, false, nil
	}
	return details[0], true, nil
}

// ReplaceStreamDetails inserts or replaces the single streamdetails collection
// below the root's fileinfo element. The replacement must be one well-formed
// streamdetails element. All source bytes outside the edited range are retained.
func (d *Document) ReplaceStreamDetails(replacement []byte) error {
	if d == nil || d.root == nil {
		return fmt.Errorf("replace streamdetails: missing XML document")
	}
	fragment, err := Parse(replacement)
	if err != nil {
		return fmt.Errorf("replace streamdetails: %w", err)
	}
	if fragment.root.Name.Local != "streamdetails" {
		return fmt.Errorf("replace streamdetails: fragment root is %q, not streamdetails", fragment.root.Name.Local)
	}
	newDetails := fragment.data[fragment.root.start:fragment.root.end]

	fileinfo, exists, err := d.FileInfo()
	if err != nil {
		return fmt.Errorf("replace streamdetails: %w", err)
	}
	if !exists {
		insertion := make([]byte, 0, len(newDetails)+len("<fileinfo></fileinfo>"))
		insertion = append(insertion, "<fileinfo>"...)
		insertion = append(insertion, newDetails...)
		insertion = append(insertion, "</fileinfo>"...)
		return d.insertChild(d.root, insertion)
	}
	details, exists, err := streamDetailsElement(fileinfo)
	if err != nil {
		return fmt.Errorf("replace streamdetails: %w", err)
	}
	if exists {
		return d.replaceRange(details.start, details.end, newDetails)
	}
	return d.insertChild(fileinfo, newDetails)
}

func (d *Document) insertChild(parent *Element, child []byte) error {
	if !parent.selfClosing {
		return d.replaceRange(parent.closeStart, parent.closeStart, child)
	}

	source := d.data[parent.start:parent.end]
	slash := bytes.LastIndex(source, []byte("/>"))
	if slash < 0 {
		return fmt.Errorf("replace streamdetails: cannot expand self-closing element %q", parent.Name.Local)
	}
	name := sourceElementName(source)
	if name == "" {
		return fmt.Errorf("replace streamdetails: cannot determine element name %q", parent.Name.Local)
	}
	updated := make([]byte, 0, len(source)+len(child)+len(name)+3)
	updated = append(updated, source[:slash]...)
	updated = append(updated, '>')
	updated = append(updated, child...)
	updated = append(updated, "</"...)
	updated = append(updated, name...)
	updated = append(updated, '>')
	return d.replaceRange(parent.start, parent.end, updated)
}

func (d *Document) replaceRange(start, end int, replacement []byte) error {
	if start < 0 || end < start || end > len(d.data) {
		return fmt.Errorf("replace streamdetails: invalid XML source range")
	}
	updated := make([]byte, 0, len(d.data)-(end-start)+len(replacement))
	updated = append(updated, d.data[:start]...)
	updated = append(updated, replacement...)
	updated = append(updated, d.data[end:]...)
	reparsed, err := Parse(updated)
	if err != nil {
		return fmt.Errorf("replace streamdetails: validate updated XML: %w", err)
	}
	reparsed.source = d.source
	*d = *reparsed
	return nil
}

// SaveAtomic writes the current document through a same-directory temporary
// file, preserving the source permissions and atomically renaming it. The
// document must come from ReadFile; changed, replaced, or symlink sources fail.
func (d *Document) SaveAtomic(path string) (returnErr error) {
	if d == nil || d.root == nil {
		return fmt.Errorf("save NFO: missing XML document")
	}
	if d.source == nil {
		return fmt.Errorf("save NFO %s: source state is unavailable; use ReadFile", path)
	}
	if filepath.Clean(path) != d.source.path {
		return fmt.Errorf("save NFO %s: destination differs from the read source", path)
	}
	mode := d.source.info.Mode().Perm()

	temporary, err := os.CreateTemp(filepath.Dir(path), ".rename-tool-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary NFO beside %s: %w", path, err)
	}
	temporaryPath := temporary.Name()
	defer func() {
		if temporary != nil {
			if err := temporary.Close(); returnErr == nil && err != nil {
				returnErr = fmt.Errorf("close temporary NFO %s: %w", temporaryPath, err)
			}
		}
		_ = os.Remove(temporaryPath)
	}()

	if err := temporary.Chmod(mode); err != nil {
		return fmt.Errorf("preserve NFO permissions for %s: %w", path, err)
	}
	if _, err := temporary.Write(d.data); err != nil {
		return fmt.Errorf("write temporary NFO for %s: %w", path, err)
	}
	if err := temporary.Sync(); err != nil {
		return fmt.Errorf("flush temporary NFO for %s: %w", path, err)
	}
	newInfo, err := temporary.Stat()
	if err != nil {
		return fmt.Errorf("stat temporary NFO for %s: %w", path, err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close temporary NFO for %s: %w", path, err)
	}
	temporary = nil
	if _, err := d.validateSource(path); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("atomically replace NFO %s: %w", path, err)
	}
	d.source.digest = sha256.Sum256(d.data)
	d.source.info = newInfo
	return nil
}

func (d *Document) validateSource(path string) (os.FileInfo, error) {
	if d.source == nil {
		return nil, fmt.Errorf("save NFO %s: source state is unavailable; use ReadFile", path)
	}
	if filepath.Clean(path) != d.source.path {
		return nil, fmt.Errorf("save NFO %s: destination differs from the read source", path)
	}
	before, err := fsstate.RegularFile(path)
	if err != nil {
		return nil, fmt.Errorf("save NFO %s: %w", path, err)
	}
	if !fsstate.Same(d.source.info, before) {
		return nil, fmt.Errorf("save NFO %s: source changed or was replaced after reading", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("save NFO %s: reread source: %w", path, err)
	}
	after, err := fsstate.RegularFile(path)
	if err != nil {
		return nil, fmt.Errorf("save NFO %s: %w", path, err)
	}
	if !fsstate.Same(d.source.info, after) || !fsstate.Same(before, after) || sha256.Sum256(data) != d.source.digest {
		return nil, fmt.Errorf("save NFO %s: source changed or was replaced after reading", path)
	}
	return after, nil
}

func sourceIsSelfClosing(source []byte) bool {
	trimmed := bytes.TrimSpace(source)
	return len(trimmed) >= 2 && bytes.HasSuffix(trimmed, []byte("/>"))
}

func sourceElementName(source []byte) string {
	if len(source) < 2 || source[0] != '<' {
		return ""
	}
	end := 1
	for end < len(source) && !bytes.ContainsRune([]byte(" \t\r\n/>"), rune(source[end])) {
		end++
	}
	return string(source[1:end])
}
