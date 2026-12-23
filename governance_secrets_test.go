// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package extensions

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/highfivelabs/krm-rest-runtime/descriptor"
	apifake "github.com/highfivelabs/krm-rest-runtime/fake"
	"github.com/highfivelabs/krm-rest-runtime/reconciler"
)

// The two kinds whose spec takes a secret: it comes from a Secret, goes to
// the API and never reaches status, even from an API that echoed it (the fake
// does). Nor does the provider's account ID, where one of Okta's own examples
// has the token. A provider's new token is sent; an app account's new password is not,
// as Okta's update does not take one.
func TestSecretFieldsStayOutOfStatus(t *testing.T) {
	for _, c := range []struct {
		kind, field string
		spec        map[string]any
		rotates     bool
	}{
		{"TelephonyProvider", "providerAuthToken", map[string]any{"providerName": "TWILIO", "providerSid": "sid-value"}, true},
		{"PrivilegedAppServiceAccount", "password", map[string]any{"name": "a", "username": "u", "containerOrn": "orn"}, false},
	} {
		t.Run(c.kind, func(t *testing.T) {
			f, err := descriptor.Parse(Types)
			if err != nil {
				t.Fatal(err)
			}
			var k *descriptor.Kind
			for i := range f.Kinds {
				if f.Kinds[i].Kind == c.kind {
					k = &f.Kinds[i]
				}
			}
			api := apifake.New(f)
			var writes []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method == http.MethodPost || req.Method == http.MethodPatch {
					var body strings.Builder
					_, _ = fmt.Fprint(&body, req.Method, " ")
					req.Body = tee{req.Body, &body}
					defer func() { writes = append(writes, body.String()) }()
				}
				api.ServeHTTP(w, req)
			}))
			defer srv.Close()

			obj := &unstructured.Unstructured{Object: map[string]any{}}
			obj.SetGroupVersionKind(k.GVK())
			obj.SetNamespace("ns")
			obj.SetName("sample")
			c.spec["secretRefs"] = map[string]any{c.field: map[string]any{"name": "value", "key": "v"}}
			obj.Object["spec"] = c.spec
			conn := &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{"baseURL": srv.URL, "secretRef": map[string]any{"name": "creds"}}}}
			conn.SetGroupVersionKind(f.ConnectionGVK())
			conn.SetNamespace("ns")
			conn.SetName("default")
			secret := func(name, key, v string) *corev1.Secret {
				return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: name}, Data: map[string][]byte{key: []byte(v)}}
			}
			mapper := meta.NewDefaultRESTMapper(nil)
			mapper.Add(k.GVK(), meta.RESTScopeNamespace)
			mapper.Add(f.ConnectionGVK(), meta.RESTScopeNamespace)
			mapper.Add(corev1.SchemeGroupVersion.WithKind("Secret"), meta.RESTScopeNamespace)
			scheme := k8sruntime.NewScheme()
			_ = corev1.AddToScheme(scheme)
			cl := fake.NewClientBuilder().WithScheme(scheme).WithRESTMapper(mapper).
				WithObjects(secret("creds", "apiToken", "t"), secret("value", "v", "first-value"), conn, obj).WithStatusSubresource(obj).Build()
			r := &reconciler.Reconciler{Client: cl, Kind: k, Vendor: Vendor, Connection: f.ConnectionGVK(), Kinds: reconciler.KindsByName(f)}
			req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "ns", Name: "sample"}}
			sync := func() {
				t.Helper()
				writes = nil
				if _, err := r.Reconcile(context.Background(), req); err != nil {
					t.Fatal(err)
				}
				got := obj.DeepCopy()
				if err := cl.Get(context.Background(), req.NamespacedName, got); err != nil {
					t.Fatal(err)
				}
				status := fmt.Sprint(got.Object["status"])
				if strings.Contains(status, "-value") || !strings.Contains(status, "status:True") {
					t.Fatalf("status: %s", status)
				}
			}
			sync()
			if len(writes) != 1 || !strings.Contains(writes[0], "first-value") {
				t.Fatalf("create: %q", writes)
			}
			if err := cl.Update(context.Background(), secret("value", "v", "second-value")); err != nil {
				t.Fatal(err)
			}
			sync()
			sent := strings.Contains(strings.Join(writes, "\n"), "second-value")
			if sent != c.rotates {
				t.Fatalf("new value sent = %v, want %v: %q", sent, c.rotates, writes)
			}
		})
	}
}

type tee struct {
	io.ReadCloser
	to *strings.Builder
}

func (r tee) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.to.Write(p[:n])
	return n, err
}
