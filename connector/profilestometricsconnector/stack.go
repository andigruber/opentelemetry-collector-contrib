// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestometricsconnector // import "github.com/open-telemetry/opentelemetry-collector-contrib/connector/profilestometricsconnector"

import (
	"fmt"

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

// resolveStack resolves a StackIndex into an ordered list of frameDetails (root -> leaf).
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

	var frames []frameDetail
	for i := locIndices.Len() - 1; i >= 0; i-- {
		locIdx := locIndices.At(i)
		if int(locIdx) >= dict.LocationTable().Len() {
			continue
		}
		loc := dict.LocationTable().At(int(locIdx))
		addrHex := fmt.Sprintf("0x%x", loc.Address())

		mappingName := ""
		if loc.MappingIndex() != 0 && int(loc.MappingIndex()) < dict.MappingTable().Len() {
			m := dict.MappingTable().At(int(loc.MappingIndex()))
			if m.FilenameStrindex() != 0 && int(m.FilenameStrindex()) < dict.StringTable().Len() {
				mappingName = dict.StringTable().At(int(m.FilenameStrindex()))
			}
		}

		lines := loc.Lines()
		if lines.Len() == 0 {
			label := resolveFallbackLabel(mappingName, addrHex)
			frames = append(frames, frameDetail{
				label:   label,
				address: addrHex,
				mapping: mappingName,
			})
			continue
		}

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

func resolveFunctionLabel(name, systemName, mappingName, addrHex string) string {
	if name != "" {
		return name
	}
	if systemName != "" {
		return systemName
	}
	return resolveFallbackLabel(mappingName, addrHex)
}

func resolveFallbackLabel(mappingName, addrHex string) string {
	if mappingName != "" {
		return mappingName + "@" + addrHex
	}
	return addrHex
}

func tableStr(dict pprofile.ProfilesDictionary, idx int32) string {
	if idx == 0 || int(idx) >= dict.StringTable().Len() {
		return ""
	}
	return dict.StringTable().At(int(idx))
}

// buildStackBody joins frame labels with semicolons (root->leaf).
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

// truncateStackFromRoot keeps only the last maxDepth frames (leaf frames).
// If maxDepth is 0 or >= len(frames), returns frames unchanged.
// Prepends "..." as the first frame label to signal truncation.
func truncateStackFromRoot(frames []frameDetail, maxDepth int) []frameDetail {
	if maxDepth <= 0 || len(frames) <= maxDepth {
		return frames
	}
	truncated := make([]frameDetail, maxDepth+1)
	truncated[0] = frameDetail{label: "..."}
	copy(truncated[1:], frames[len(frames)-maxDepth:])
	return truncated
}

// leafFunction returns the label of the last (leaf) frame, or "" if empty.
func leafFunction(frames []frameDetail) string {
	if len(frames) == 0 {
		return ""
	}
	return frames[len(frames)-1].label
}
