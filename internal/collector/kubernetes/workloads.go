package kubernetes

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// Labels Kubernetes and Knative put on pods.
const (
	labelKnative      = "serving.knative.dev/service"
	labelTemplateHash = "pod-template-hash"
	kindKnative       = "Knative service"
)

// workload is an app of the cluster while it is put together: its pods come and go under new names with every update, the
// workload stays (decision 0139).
type workload struct {
	model.ClusterWorkload
	known    bool // a Deployment, StatefulSet or DaemonSet says how many pods it wants
	pods     []*Pod
	digest   string
	problems []string
	uses     []EnvVar
	install  *model.Install
}

// workloads are a cluster's apps by ID.
type workloads struct {
	byID  map[string]*workload
	alias map[string]string // a Deployment's own ID → its workload's, where they differ (Knative)
}

func (ws *workloads) get(ns, name, kind string) *workload {
	id := ns + "/" + name
	w := ws.byID[id]
	if w != nil && w.Kind != kind {
		// Two kinds with one name in a namespace (a Deployment and a DaemonSet "agent").
		id += " (" + kind + ")"
		w = ws.byID[id]
	}
	if w == nil {
		w = &workload{ClusterWorkload: model.ClusterWorkload{ID: id, Namespace: ns, Name: name, Kind: kind, DeviceKey: "app:" + id}}
		ws.byID[id] = w
	}
	return w
}

// sorted lists them by ID.
func (ws *workloads) sorted() []*workload {
	out := make([]*workload, 0, len(ws.byID))
	for _, w := range ws.byID {
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

var cronRun = regexp.MustCompile(`-\d{8,}$`)

// ownerOf names the workload a pod belongs to. ok = false: a Job's pod, which runs once and goes.
func ownerOf(p *Pod) (name, kind string, ok bool) {
	if s := p.Metadata.Labels[labelKnative]; s != "" {
		return s, kindKnative, true
	}
	for _, o := range p.Metadata.Owners {
		if !o.Controller && len(p.Metadata.Owners) > 1 {
			continue
		}
		switch o.Kind {
		case "Job":
			return cronRun.ReplaceAllString(o.Name, ""), "Job", false
		case "ReplicaSet":
			if h := p.Metadata.Labels[labelTemplateHash]; h != "" && strings.HasSuffix(o.Name, "-"+h) {
				return strings.TrimSuffix(o.Name, "-"+h), "Deployment", true
			}
		case "Node": // a control plane part: "kube-apiserver-<node>"
			return strings.TrimSuffix(p.Metadata.Name, "-"+o.Name), "Static pod", true
		}
		return o.Name, o.Kind, true
	}
	return p.Metadata.Name, "Pod", true
}

// readWorkloads puts the pods and the workloads' own records together.
func readWorkloads(pods []Pod, own map[string][]Workload, in func(ns string) bool) *workloads {
	ws := &workloads{byID: map[string]*workload{}, alias: map[string]string{}}
	for _, kind := range []string{"Deployment", "StatefulSet", "DaemonSet"} {
		for i := range own[kind] {
			o := &own[kind][i]
			ns, name, k := o.Metadata.Namespace, o.Metadata.Name, kind
			if name == "" || !in(ns) {
				continue
			}
			if s := o.Spec.Template.Metadata.Labels[labelKnative]; s != "" {
				name, k = s, kindKnative // one Deployment per revision
			}
			w := ws.get(ns, name, k)
			ws.alias[ns+"/"+o.Metadata.Name] = w.ID
			w.known = true
			if w.install == nil {
				w.install = installOf(kind, o)
			}
			switch {
			case kind == "DaemonSet":
				w.Want += o.Status.Desired
			case o.Spec.Replicas != nil:
				w.Want += *o.Spec.Replicas
			default:
				w.Want++
			}
			for _, c := range o.Spec.Template.Spec.Containers {
				if w.Image == "" {
					w.Image = c.Image
				}
				for _, e := range c.Env {
					if len(e.Services) > 0 {
						w.uses = append(w.uses, e)
					}
				}
			}
		}
	}
	for i := range pods {
		p := &pods[i]
		if p.Metadata.Name == "" || !in(p.Metadata.Namespace) || strings.EqualFold(p.Status.Phase, "Succeeded") {
			continue
		}
		name, kind, ok := ownerOf(p)
		if !ok || kind != "Pod" && strings.EqualFold(p.Status.Phase, "Failed") {
			continue // an evicted pod its workload has replaced
		}
		w := ws.get(p.Metadata.Namespace, name, kind)
		w.pods = append(w.pods, p)
	}
	for _, w := range ws.byID {
		w.grade()
	}
	return ws
}

// grade works out a workload's state from its pods.
func (w *workload) grade() {
	if !w.known {
		w.Want = len(w.pods)
	}
	for _, p := range w.pods {
		if podReady(p) {
			w.Ready++
		}
		if n := p.Spec.NodeName; n != "" && !slices.Contains(w.Nodes, n) {
			w.Nodes = append(w.Nodes, n)
		}
		for _, x := range podProblems(p) {
			if !slices.Contains(w.problems, x) {
				w.problems = append(w.problems, x)
			}
		}
		if img, digest := primaryImage(p); img != "" && (w.digest == "" || podReady(p)) {
			w.Image, w.digest = img, digest
		}
	}
	sort.Strings(w.Nodes)
	sort.Strings(w.problems)
	switch {
	case w.Ready > 0, w.Want == 0 && w.Kind == kindKnative: // Knative stops what nobody asks for, and starts it again
		w.Status = model.StatusUp
	default:
		w.Status = model.StatusDown
	}
	w.Reasons = slices.Clone(w.problems)
	if w.Ready < w.Want {
		w.Reasons = append([]string{strconv.Itoa(w.Ready) + " of " + strconv.Itoa(w.Want) + " ready"}, w.Reasons...)
	}
}

// health is what the workload's own checks say. Fewer pods than wanted without a reason is what every update looks like
// for a while, so that alone is no warning.
func (w *workload) health() model.HealthStatus {
	switch {
	case len(w.problems) > 0 && w.Ready == 0:
		return model.HealthDegraded
	case len(w.problems) > 0:
		return model.HealthWarning
	case w.Ready < w.Want:
		return model.HealthUnknown
	}
	return model.HealthOK
}

func podReady(p *Pod) bool {
	if !strings.EqualFold(p.Status.Phase, "Running") {
		return false
	}
	for _, c := range p.Status.Conditions {
		if c.Type == "Ready" {
			return strings.EqualFold(c.Status, "True")
		}
	}
	for _, cs := range p.Status.ContainerStatuses {
		if !cs.Ready {
			return false
		}
	}
	return true
}

// Reasons a container waits that don't pass by themselves.
var stuckReasons = []string{"CrashLoopBackOff", "ImagePullBackOff", "ErrImagePull", "InvalidImageName", "CreateContainerConfigError",
	"CreateContainerError", "RunContainerError"}

func podProblems(p *Pod) (out []string) {
	for _, cs := range p.Status.ContainerStatuses {
		if cs.State != nil && cs.State.Waiting != nil && slices.Contains(stuckReasons, cs.State.Waiting.Reason) {
			out = append(out, fmt.Sprintf("%s: %s", cs.Name, cs.State.Waiting.Reason))
		}
	}
	for _, c := range p.Status.Conditions {
		if c.Type == "PodScheduled" && c.Reason == "Unschedulable" {
			out = append(out, "no node has room for it")
		}
	}
	return out
}

// primaryImage is the image of a pod's first container and its digest.
func primaryImage(p *Pod) (image, digest string) {
	if len(p.Spec.Containers) == 0 {
		return "", ""
	}
	first := p.Spec.Containers[0]
	for _, cs := range p.Status.ContainerStatuses {
		if cs.Name == first.Name {
			if _, after, ok := strings.Cut(cs.ImageID, "sha256:"); ok && strings.Contains(cs.ImageID, "@") {
				digest = "sha256:" + after
			}
		}
	}
	return first.Image, digest
}

// behind lists the workloads a service leads to: the ones whose pods its selector picks, or, when none runs, the one of its name.
func (ws *workloads) behind(svcs map[string]*Service, ns, name string) []string {
	var out []string
	if s := svcs[ns+"/"+name]; s != nil && len(s.Spec.Selector) > 0 {
		for _, w := range ws.sorted() {
			if w.Namespace == ns && slices.ContainsFunc(w.pods, func(p *Pod) bool { return selects(s.Spec.Selector, p.Metadata.Labels) }) {
				out = append(out, w.ID)
			}
		}
	}
	if id := ns + "/" + name; len(out) == 0 && ws.byID[id] != nil {
		out = append(out, id)
	}
	return out
}

func selects(sel, labels map[string]string) bool {
	for k, v := range sel {
		if labels[k] != v {
			return false
		}
	}
	return true
}
