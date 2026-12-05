// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Dimitar Grigorov

package handler

import (
	"fmt"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// availableMemory is a variable so a test can stand in for the operating system.
var availableMemory = systemAvailableMemory

// largeFileFrom is the size from which an operation that holds the file measures memory and logs; below it nothing is measured.
const largeFileFrom = 16 << 20

// memoryOutlook is one measurement taken for one large operation: what it will hold against what is free.
type memoryOutlook struct {
	need      uint64
	available uint64
	known     bool // false below largeFileFrom and where the system cannot say
}

// measureMemory takes the one measurement and logs it; how names the path taken ("in memory", "streamed").
func measureMemory(operation, path string, size int64, need uint64, how string) memoryOutlook {
	if size < largeFileFrom {
		return memoryOutlook{}
	}
	outlook := memoryOutlook{need: need}
	outlook.available, outlook.known = availableMemory()
	slog.Info("large file operation", "operation", operation, "path", path, "size", size, "how", how,
		"estimatedBytes", need, "availableBytes", outlook.available, "availableKnown", outlook.known)
	return outlook
}

// refuseEdit is the one case that is an error rather than a note: even floor, the least the edit can hold, is more than what is free.
func (m memoryOutlook) refuseEdit(path string, floor uint64) *mcp.CallToolResult {
	if !m.known || floor <= m.available {
		return nil
	}
	return errorResult(fmt.Sprintf("out of memory: editing %s holds at least %d MB and the machine has %d MB free right now. NOTHING was changed. Free some memory and retry",
		path, floor>>20, m.available>>20))
}

// warning is for the model, and only when the operation takes more than half of what is free.
func (m memoryOutlook) warning() string {
	if !m.known || m.need <= m.available/2 {
		return ""
	}
	return fmt.Sprintf("This call holds about %d MB in memory and %d MB are free on the machine right now. "+
		"It worked; for further work on this file prefer reads with offset and limit and grep_text_files, which stream.",
		m.need>>20, m.available>>20)
}
