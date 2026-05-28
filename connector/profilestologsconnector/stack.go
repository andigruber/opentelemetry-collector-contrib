// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestologsconnector // import "github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestologsconnector"

import (
	"fmt"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pprofile"
)

// frameDetail holds resolved information about a single stack frame.
type frameDetail struct {
	label      string
	funcName   string
	systemName string
	filename   string
	line       int64
	column     int64
	address    string
	mapping    string
}

// resolveStack resolves a StackIndex into an ordered list of frameDetails (root → leaf).
// Returns nil if the stack is empty or StackIndex == 0 (sentinel).
func resolveStack(stackIndex int32, dict pprofile.ProfilesDictionary) []frameDetail {
	if stackIndex == 0 || dict.StackTable().Len() == 0 {
		return nil
	}
	if int(stackIndex) >= dict.StackTable().Len() {
		return nil
	}
	stack := dict.StackTable().At(int(stackIndex))
	locIndices := stack.LocationIndices()
	if locIndices.Len() == 0 {
		return nil
	}

	// locIndices[0] = leaf, locIndices[last] = root.
	// We want root→leaf, so iterate from last to first.
	var frames []frameDetail
	for i := locIndices.Len() - 1; i >= 0; i-- {
		locIdx := locIndices.At(i)
		if int(locIdx) >= dict.LocationTable().Len() {
			continue
		}
		loc := dict.LocationTable().At(int(locIdx))
		addrHex := fmt.Sprintf("0x%x", loc.Address())

		// Determine mapping name for fallback.
		mappingName := ""
		if loc.MappingIndex() != 0 && int(loc.MappingIndex()) < dict.MappingTable().Len() {
			m := dict.MappingTable().At(int(loc.MappingIndex()))
			if m.FilenameStrindex() != 0 && int(m.FilenameStrindex()) < dict.StringTable().Len() {
				mappingName = dict.StringTable().At(int(m.FilenameStrindex()))
			}
		}

		lines := loc.Lines()
		if lines.Len() == 0 {
			// No lines: emit one frame using the mapping/address fallback.
			label := resolveFallbackLabel(mappingName, addrHex)
			frames = append(frames, frameDetail{
				label:   label,
				address: addrHex,
				mapping: mappingName,
			})
			continue
		}

		// Walk lines from last to first (outermost/caller → innermost/callee).
		for li := lines.Len() - 1; li >= 0; li-- {
			ln := lines.At(li)
			funcName, systemName, filename := resolveFunctionNames(ln.FunctionIndex(), dict)
			label := resolveFunctionLabel(funcName, systemName, mappingName, addrHex)
			frames = append(frames, frameDetail{
				label:      label,
				funcName:   funcName,
				systemName: systemName,
				filename:   filename,
				line:       ln.Line(),
				column:     ln.Column(),
				address:    addrHex,
				mapping:    mappingName,
			})
		}
	}
	return frames
}

// resolveFunctionNames returns (name, systemName, filename) for a function index.
func resolveFunctionNames(funcIdx int32, dict pprofile.ProfilesDictionary) (string, string, string) {
	if funcIdx == 0 || int(funcIdx) >= dict.FunctionTable().Len() {
		return "", "", ""
	}
	fn := dict.FunctionTable().At(int(funcIdx))
	name := tableStr(dict, fn.NameStrindex())
	systemName := tableStr(dict, fn.SystemNameStrindex())
	filename := tableStr(dict, fn.FilenameStrindex())
	return name, systemName, filename
}

// resolveFunctionLabel returns the best available frame label.
func resolveFunctionLabel(name, systemName, mappingName, addrHex string) string {
	if name != "" {
		return name
	}
	if systemName != "" {
		return systemName
	}
	return resolveFallbackLabel(mappingName, addrHex)
}

// resolveFallbackLabel returns a label from mapping+address or bare address.
func resolveFallbackLabel(mappingName, addrHex string) string {
	if mappingName != "" {
		return mappingName + "@" + addrHex
	}
	return addrHex
}

// tableStr safely retrieves a string from the StringTable by index.
// Returns "" if index is 0 (sentinel) or out-of-bounds.
func tableStr(dict pprofile.ProfilesDictionary, idx int32) string {
	if idx == 0 || int(idx) >= dict.StringTable().Len() {
		return ""
	}
	return dict.StringTable().At(int(idx))
}

// buildStackBody joins frame labels with semicolons (root→leaf).
func buildStackBody(frames []frameDetail) string {
	if len(frames) == 0 {
		return ""
	}
	var b []byte
	for i, f := range frames {
		if i > 0 {
			b = append(b, ';')
		}
		b = append(b, f.label...)
	}
	return string(b)
}

// setStackFrameDetailAttrs sets the per-frame detail attributes on the log record attributes map.
func setStackFrameDetailAttrs(attrs pcommon.Map, frames []frameDetail) {
	if len(frames) == 0 {
		return
	}

	frameLabels := attrs.PutEmptySlice("profile.stack.frames")
	funcNames := attrs.PutEmptySlice("profile.stack.functions")
	sysNames := attrs.PutEmptySlice("profile.stack.system_names")
	filenames := attrs.PutEmptySlice("profile.stack.filenames")
	lines := attrs.PutEmptySlice("profile.stack.lines")
	columns := attrs.PutEmptySlice("profile.stack.columns")
	addresses := attrs.PutEmptySlice("profile.stack.addresses")
	mappings := attrs.PutEmptySlice("profile.stack.mappings")

	for _, f := range frames {
		frameLabels.AppendEmpty().SetStr(f.label)
		funcNames.AppendEmpty().SetStr(f.funcName)
		sysNames.AppendEmpty().SetStr(f.systemName)
		filenames.AppendEmpty().SetStr(f.filename)
		lines.AppendEmpty().SetInt(f.line)
		columns.AppendEmpty().SetInt(f.column)
		addresses.AppendEmpty().SetStr(f.address)
		mappings.AppendEmpty().SetStr(f.mapping)
	}
}
