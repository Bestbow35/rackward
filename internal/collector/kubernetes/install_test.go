package kubernetes

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestInstallOf(t *testing.T) {
	for name, x := range map[string]struct{ meta, by, ns string }{
		"manifest":      {`"namespace":"apps"`, model.InstallKubectl, "apps"},
		"helm":          {`"namespace":"apps","annotations":{"meta.helm.sh/release-name":"blog","meta.helm.sh/release-namespace":"web"}`, model.InstallHelm, "web"},
		"flux":          {`"namespace":"apps","labels":{"helm.toolkit.fluxcd.io/name":"blog"},"annotations":{"meta.helm.sh/release-name":"blog"}`, model.InstallGitOps, "apps"},
		"argo":          {`"namespace":"apps","annotations":{"argocd.argoproj.io/tracking-id":"x:apps/Deployment:apps/web"}`, model.InstallGitOps, "apps"},
		"k3s add-on":    {`"namespace":"kube-system","annotations":{"objectset.rio.cattle.io/owner-gvk":"k3s.cattle.io/v1, Kind=Addon"}`, model.InstallK3s, "kube-system"},
		"k3s's Traefik": {`"namespace":"kube-system","annotations":{"meta.helm.sh/release-name":"traefik"}`, model.InstallK3s, "kube-system"},
		"own Traefik":   {`"namespace":"proxy","annotations":{"meta.helm.sh/release-name":"traefik"}`, model.InstallHelm, "proxy"},
	} {
		var w Workload
		if err := json.Unmarshal([]byte(`{"metadata":{"name":"web",`+x.meta+`},"spec":{"template":{"spec":{"containers":[{"name":"c1","image":"nginx:1"},{"name":"c2","image":"b"}]}}}}`), &w); err != nil {
			t.Fatal(err)
		}
		if in := installOf("Deployment", &w); in.By != x.by || in.Namespace != x.ns || in.Workload != "deployment/web" || in.Container != "c1" {
			t.Errorf("%s = %+v", name, in)
		}
	}
}

// Annotations can hold whole manifests: only the marks are kept.
func TestMarks(t *testing.T) {
	var w Workload
	if err := json.Unmarshal([]byte(`{"metadata":{"name":"web","annotations":{"kubectl.kubernetes.io/last-applied-configuration":"hunter2","meta.helm.sh/release-name":"blog"}}}`), &w); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(w)
	if strings.Contains(string(b), "hunter2") || !strings.Contains(string(b), "blog") {
		t.Errorf("kept %s", b)
	}
}
