package kubernetes

import (
	"cmp"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// installOf says what looks after a workload (decision 0183), by the marks it
// leaves: k3s on its own parts, Argo CD and Flux on what they keep as it is in
// Git, Helm on its releases. No mark: a manifest someone applied.
func installOf(kind string, w *Workload) *model.Install {
	l, a := w.Metadata.Labels, w.Metadata.Annotations
	in := &model.Install{By: model.InstallKubectl, Namespace: w.Metadata.Namespace, Workload: strings.ToLower(kind) + "/" + w.Metadata.Name}
	if s := w.Spec.Template.Metadata.Labels[labelKnative]; s != "" {
		in.Workload = "ksvc/" + s
	}
	for _, c := range w.Spec.Template.Spec.Containers {
		if c.Image != "" {
			in.Container = c.Name // the image readWorkloads takes
			break
		}
	}
	in.Release = a[markRelease]
	switch {
	// k3s's own: its add-ons, the load balancer it runs for a Service, and the Traefik it installs.
	case strings.HasPrefix(a[markK3s], "k3s.cattle.io/"),
		in.Namespace == "kube-system" && (a[markK3s] != "" || in.Release == "traefik"):
		in.By = model.InstallK3s
	case cmp.Or(l[markFluxHelm], l[markFlux], a[markArgo], l[markArgoLabel]) != "":
		in.By = model.InstallGitOps
	case in.Release != "":
		in.By, in.Namespace = model.InstallHelm, cmp.Or(a[markReleaseNS], in.Namespace)
	}
	return in
}
