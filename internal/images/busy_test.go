package images

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestBusyPrivateImageServiceIsUnavailableAndNeverGeometryFailureOrRetry(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("X-Body-Error", "body_proportions_changed")
		w.Header().Set("X-Face-Error", "face_pose_changed")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	face := FaceGuard{Endpoint: server.URL}
	body := BodyGuard{Endpoint: server.URL}
	cases := []struct {
		name, want string
		run        func(context.Context) error
	}{
		{"face", "face_protection_unavailable", func(ctx context.Context) error { return face.Validate(ctx, []byte("fixture")) }},
		{"body", "body_protection_unavailable", func(ctx context.Context) error { return body.Validate(ctx, []byte("fixture")) }},
		{"cutout", "person_cutout_unavailable", func(ctx context.Context) error { _, err := Cutout(server.URL)(ctx, []byte("fixture")); return err }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := calls.Load()
			if err := tc.run(t.Context()); err == nil || err.Error() != tc.want {
				t.Fatalf("want capacity error %s, got %v", tc.want, err)
			}
			if calls.Load()-before != 1 {
				t.Fatal("capacity failure must not trigger a hidden retry")
			}
		})
	}
}
