package docker

import (
	"path"
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// Docker's own labels on a container of a compose project or a swarm stack.
const (
	labelProject = "com.docker.compose.project"
	labelDir     = "com.docker.compose.project.working_dir"
	labelFiles   = "com.docker.compose.project.config_files"
	labelService = "com.docker.compose.service"
	labelStack   = "com.docker.stack.namespace"
	labelSwarm   = "com.docker.swarm.service.name"
)

var installLabels = []string{labelProject, labelDir, labelFiles, labelService, labelStack, labelSwarm}

// usualFiles are the names docker compose finds by itself.
var usualFiles = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}

// Split parts a container's labels into Homepage's and how it was made.
// whole: every label was in the list, so none of Docker's means that there is
// no compose file. Komodo's list has no labels at all.
func (h HomeLabels) Split(whole bool) (map[string]string, *model.Install) {
	home := map[string]string{}
	for k, v := range h {
		if !slices.Contains(installLabels, k) {
			home[k] = v
		}
	}
	if len(home) == 0 {
		home = nil
	}
	switch {
	case h[labelStack] != "":
		return home, &model.Install{By: model.InstallSwarm, Project: h[labelStack], Service: h[labelSwarm]}
	case h[labelProject] != "":
		in := &model.Install{By: model.InstallCompose, Project: h[labelProject], Dir: h[labelDir], Service: h[labelService]}
		var files []string
		for _, f := range strings.Split(h[labelFiles], ",") {
			if f != "" {
				files = append(files, f)
			}
		}
		if len(files) > 1 || len(files) == 1 && (path.Dir(files[0]) != path.Clean(in.Dir) || !slices.Contains(usualFiles, path.Base(files[0]))) {
			in.Files = files
		}
		return home, in
	case whole:
		return home, &model.Install{By: model.InstallRun}
	}
	return home, nil
}
