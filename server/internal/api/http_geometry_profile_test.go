// SPDX-License-Identifier: Apache-2.0
package api

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"ifcviewer/server/internal/editing"
)

func httpGeometryBytes(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	mib, err := strconv.Atoi(raw)
	if err != nil || mib < 1 || mib > 256 {
		return 0, fmt.Errorf("SOURCEAEC_BENCH_GEOMETRY_MIB must be an integer from 1 to 256")
	}
	return mib << 20, nil
}
func httpGeometryParams(sequence uint64, size int) map[string]any {
	params := map[string]any{"name": fmt.Sprintf("synthetic-%d", sequence), "x": float64(sequence%10 + 1)}
	if size > 0 {
		params["target_bytes"] = size
	}
	return params
}
func TestHTTPGeometryProfilePreservesTargetOnParameterEdits(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		bytes int
		bad   bool
	}{
		{"", 0, false}, {"8", 8 << 20, false}, {"256", 256 << 20, false}, {"0", 0, true}, {"257", 0, true}, {"8.5", 0, true}, {"invalid", 0, true},
	} {
		got, err := httpGeometryBytes(tc.raw)
		if (err != nil) != tc.bad || got != tc.bytes {
			t.Fatalf("%s: %d %v", tc.raw, got, err)
		}
	}
	if httpGeometryParams(3, 8<<20)["target_bytes"] != 8<<20 {
		t.Fatal("parameter mutation dropped the geometry size")
	}
	if _, exists := httpGeometryParams(3, 0)["target_bytes"]; exists {
		t.Fatal("default fixture unexpectedly uses a size profile")
	}
}
func TestLargeHTTPGeometryProfileIsInspectable(t *testing.T) {
	if os.Getenv("SOURCEAEC_TEST_GEOMETRY") != "1" {
		t.Skip("external geometry runtime required")
	}
	for _, kind := range []string{"ifc", "dxf"} {
		t.Run(kind, func(t *testing.T) {
			product, err := editing.NewSandbox().Run(context.Background(), httpGeometryScript(kind, 8<<20), kind)
			if err != nil {
				t.Fatal(err)
			}
			if len(product.Data) < (8<<20)*9/10 || len(product.Data) > 8<<20 {
				t.Fatalf("unexpected 8MiB product: %d", len(product.Data))
			}
			if _, err := editing.Compare(product.Data, product.Data, kind); err != nil {
				t.Fatal(err)
			}
			t.Logf("%s actual geometry bytes=%d", kind, len(product.Data))
		})
	}
}
