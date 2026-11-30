//go:build integration

package queue

import (
	"strings"
	"testing"
)

// Review #72: the floor-setup busy/history check probes membership history per
// table while holding the floor lock. A plain (non-partial) table_id index keeps
// that probe an index lookup instead of a full scan of all historical members.
func TestF19MemberHistoryIndex(t *testing.T) {
	f := setup(t)
	var defs []string
	if err := f.db.Raw("SELECT indexdef FROM pg_indexes WHERE tablename='seating_assignment_tables'").Scan(&defs).Error; err != nil {
		t.Fatal(err)
	}
	for _, def := range defs {
		if strings.HasSuffix(def, "(table_id)") && !strings.Contains(def, " WHERE ") {
			return
		}
	}
	t.Fatalf("no full table_id index on seating_assignment_tables: %v", defs)
}
