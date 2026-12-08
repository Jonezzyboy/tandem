package core

import "testing"

func TestSplitPatch(t *testing.T) {
	patch := `diff --git a/go.mod b/go.mod
index 1..2 100644
--- a/go.mod
+++ b/go.mod
@@ -1,3 +1,3 @@
 module x
-require a v1
+require a v2
+// --- not a header
diff --git a/old name.go b/new name.go
similarity index 90%
rename from old name.go
rename to new name.go
diff --git a/logo.png b/logo.png
new file mode 100644
Binary files /dev/null and b/logo.png differ`
	got := splitPatch(patch)
	if len(got) != 3 {
		t.Fatalf("got %d files: %+v", len(got), got)
	}
	if f := got[0]; f.Path != "go.mod" || f.Added != 2 || f.Deleted != 1 {
		t.Errorf("go.mod = %+v", f)
	}
	if f := got[1]; f.Path != "new name.go" || f.Added != 0 {
		t.Errorf("rename = %+v", f)
	}
	if f := got[2]; f.Path != "logo.png" || !f.Binary {
		t.Errorf("binary = %+v", f)
	}
	if len(splitPatch("")) != 0 {
		t.Error("empty patch has files")
	}
}
