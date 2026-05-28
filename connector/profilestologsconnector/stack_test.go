// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package profilestologsconnector

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.opentelemetry.io/collector/pdata/pprofile"
)

// buildDict is a test helper to build a ProfilesDictionary with the given strings.
func buildDictWithStrings(strings ...string) pprofile.ProfilesDictionary {
	dict := pprofile.NewProfilesDictionary()
	// index 0 is always ""
	dict.StringTable().Append("")
	for _, s := range strings {
		dict.StringTable().Append(s)
	}
	return dict
}

// ensureSentinels ensures index-0 sentinel entries exist in the function, location,
// mapping, link, and stack tables. Safe to call multiple times (only adds if table is empty).
func ensureSentinels(dict pprofile.ProfilesDictionary) {
	if dict.FunctionTable().Len() == 0 {
		dict.FunctionTable().AppendEmpty() // sentinel at 0
	}
	if dict.LocationTable().Len() == 0 {
		dict.LocationTable().AppendEmpty() // sentinel at 0
	}
	if dict.MappingTable().Len() == 0 {
		dict.MappingTable().AppendEmpty() // sentinel at 0
	}
	if dict.LinkTable().Len() == 0 {
		dict.LinkTable().AppendEmpty() // sentinel at 0
	}
	if dict.StackTable().Len() == 0 {
		dict.StackTable().AppendEmpty() // sentinel at 0
	}
}

// addFunction adds a Function to the dict FunctionTable and returns its index.
func addFunction(dict pprofile.ProfilesDictionary, nameIdx, sysNameIdx, fileNameIdx int32) int32 {
	ensureSentinels(dict)
	fn := dict.FunctionTable().AppendEmpty()
	fn.SetNameStrindex(nameIdx)
	fn.SetSystemNameStrindex(sysNameIdx)
	fn.SetFilenameStrindex(fileNameIdx)
	return int32(dict.FunctionTable().Len() - 1)
}

// addLocation adds a Location to the dict LocationTable and returns its index.
func addLocation(dict pprofile.ProfilesDictionary, mappingIdx int32, addr uint64, funcIndices []int32) int32 {
	ensureSentinels(dict)
	loc := dict.LocationTable().AppendEmpty()
	loc.SetMappingIndex(mappingIdx)
	loc.SetAddress(addr)
	for _, fi := range funcIndices {
		line := loc.Lines().AppendEmpty()
		line.SetFunctionIndex(fi)
	}
	return int32(dict.LocationTable().Len() - 1)
}

// addStack adds a Stack to the dict StackTable and returns its index.
func addStack(dict pprofile.ProfilesDictionary, locationIndices []int32) int32 {
	ensureSentinels(dict)
	stack := dict.StackTable().AppendEmpty()
	for _, li := range locationIndices {
		stack.LocationIndices().Append(li)
	}
	return int32(dict.StackTable().Len() - 1)
}

func TestResolveStack_Empty(t *testing.T) {
	dict := buildDictWithStrings()
	// StackIndex == 0 is sentinel.
	frames := resolveStack(0, dict)
	assert.Nil(t, frames)
}

func TestResolveStack_EmptyStack(t *testing.T) {
	dict := buildDictWithStrings()
	// Add a zero sentinel stack at index 0.
	dict.StackTable().AppendEmpty()
	// Add an empty real stack at index 1.
	dict.StackTable().AppendEmpty()
	stackIdx := int32(1)
	frames := resolveStack(stackIdx, dict)
	assert.Empty(t, frames)
}

func TestResolveStack_SingleFrame(t *testing.T) {
	dict := buildDictWithStrings("main")
	// 0 = sentinel, 1 = "main"
	fnIdx := addFunction(dict, 1, 0, 0)
	locIdx := addLocation(dict, 0, 0, []int32{fnIdx})
	stackIdx := addStack(dict, []int32{locIdx})

	frames := resolveStack(stackIdx, dict)
	require.Len(t, frames, 1)
	assert.Equal(t, "main", frames[0].label)
}

func TestResolveStack_DeepStack(t *testing.T) {
	// leaf→root in LocationIndices: [leaf, middle, root]
	// resolveStack should return root→leaf: [root, middle, leaf]
	dict := buildDictWithStrings("leaf", "middle", "root")
	// Indices: 1=leaf, 2=middle, 3=root
	leafFn := addFunction(dict, 1, 0, 0)
	midFn := addFunction(dict, 2, 0, 0)
	rootFn := addFunction(dict, 3, 0, 0)
	leafLoc := addLocation(dict, 0, 0, []int32{leafFn})
	midLoc := addLocation(dict, 0, 0, []int32{midFn})
	rootLoc := addLocation(dict, 0, 0, []int32{rootFn})
	stackIdx := addStack(dict, []int32{leafLoc, midLoc, rootLoc})

	frames := resolveStack(stackIdx, dict)
	require.Len(t, frames, 3)
	assert.Equal(t, "root", frames[0].label)
	assert.Equal(t, "middle", frames[1].label)
	assert.Equal(t, "leaf", frames[2].label)
}

func TestResolveStack_InlinedFrames(t *testing.T) {
	// A location with 2 lines (inlined): lines[0]=callee(leaf), lines[1]=caller(root).
	// Walking last→first: caller first, then callee.
	dict := buildDictWithStrings("callee", "caller")
	calleeFn := addFunction(dict, 1, 0, 0)
	callerFn := addFunction(dict, 2, 0, 0)
	// Manually add location with 2 lines (ensure sentinels first via ensureSentinels).
	ensureSentinels(dict)
	loc := dict.LocationTable().AppendEmpty()
	l0 := loc.Lines().AppendEmpty()
	l0.SetFunctionIndex(calleeFn)
	l1 := loc.Lines().AppendEmpty()
	l1.SetFunctionIndex(callerFn)
	locIdx := int32(dict.LocationTable().Len() - 1)

	stackIdx := addStack(dict, []int32{locIdx})

	frames := resolveStack(stackIdx, dict)
	require.Len(t, frames, 2)
	// Walk lines last→first means caller first, callee second.
	assert.Equal(t, "caller", frames[0].label)
	assert.Equal(t, "callee", frames[1].label)
}

func TestResolveStack_FunctionNameFallback_SystemName(t *testing.T) {
	dict := buildDictWithStrings("sys_name")
	// nameIdx=0 (empty), systemNameIdx=1
	fnIdx := addFunction(dict, 0, 1, 0)
	locIdx := addLocation(dict, 0, 0, []int32{fnIdx})
	stackIdx := addStack(dict, []int32{locIdx})

	frames := resolveStack(stackIdx, dict)
	require.Len(t, frames, 1)
	assert.Equal(t, "sys_name", frames[0].label)
}

func TestResolveStack_FunctionNameFallback_MappingAtAddress(t *testing.T) {
	dict := buildDictWithStrings("libfoo.so")
	// nameIdx=0, systemName=0, but mapping with filename
	ensureSentinels(dict)
	mapping := dict.MappingTable().AppendEmpty()
	mapping.SetFilenameStrindex(1)
	mappingIdx := int32(dict.MappingTable().Len() - 1)
	fnIdx := addFunction(dict, 0, 0, 0)
	locIdx := addLocation(dict, mappingIdx, 0xdeadbeef, []int32{fnIdx})
	stackIdx := addStack(dict, []int32{locIdx})

	frames := resolveStack(stackIdx, dict)
	require.Len(t, frames, 1)
	assert.Equal(t, "libfoo.so@0xdeadbeef", frames[0].label)
}

func TestResolveStack_FunctionNameFallback_BareAddress(t *testing.T) {
	dict := buildDictWithStrings()
	fnIdx := addFunction(dict, 0, 0, 0)
	locIdx := addLocation(dict, 0, 0xabcd, []int32{fnIdx})
	stackIdx := addStack(dict, []int32{locIdx})

	frames := resolveStack(stackIdx, dict)
	require.Len(t, frames, 1)
	assert.Equal(t, "0xabcd", frames[0].label)
}

func TestResolveStack_LocationNoLines(t *testing.T) {
	dict := buildDictWithStrings("libbar.so")
	ensureSentinels(dict)
	mapping := dict.MappingTable().AppendEmpty()
	mapping.SetFilenameStrindex(1)
	mappingIdx := int32(dict.MappingTable().Len() - 1)

	loc := dict.LocationTable().AppendEmpty()
	loc.SetMappingIndex(mappingIdx)
	loc.SetAddress(0x1234)
	// No lines!
	locIdx := int32(dict.LocationTable().Len() - 1)

	stackIdx := addStack(dict, []int32{locIdx})

	frames := resolveStack(stackIdx, dict)
	require.Len(t, frames, 1)
	assert.Equal(t, "libbar.so@0x1234", frames[0].label)
}

func TestBuildStackBody(t *testing.T) {
	frames := []frameDetail{
		{label: "root"},
		{label: "middle"},
		{label: "leaf"},
	}
	assert.Equal(t, "root;middle;leaf", buildStackBody(frames))
}

func TestBuildStackBody_Empty(t *testing.T) {
	assert.Equal(t, "", buildStackBody(nil))
}
