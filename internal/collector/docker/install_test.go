package docker

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestSplitLabels(t *testing.T) {
	const c = `"com.docker.compose.project":"demo","com.docker.compose.project.working_dir":"/opt/demo","com.docker.compose.service":"web"`
	for name, x := range map[string]struct {
		labels string
		whole  bool
		want   *model.Install
	}{
		"compose":       {`{` + c + `,"com.docker.compose.project.config_files":"/opt/demo/compose.yaml","maintainer":"x"}`, true, &model.Install{By: "compose", Dir: "/opt/demo", Project: "demo", Service: "web"}},
		"other file":    {`{` + c + `,"com.docker.compose.project.config_files":"/opt/demo/prod.yml"}`, true, &model.Install{By: "compose", Dir: "/opt/demo", Project: "demo", Service: "web", Files: []string{"/opt/demo/prod.yml"}}},
		"two files":     {`{` + c + `,"com.docker.compose.project.config_files":"/opt/demo/compose.yaml,/opt/demo/b.yaml"}`, true, &model.Install{By: "compose", Dir: "/opt/demo", Project: "demo", Service: "web", Files: []string{"/opt/demo/compose.yaml", "/opt/demo/b.yaml"}}},
		"swarm":         {`{"com.docker.stack.namespace":"blog","com.docker.swarm.service.name":"blog_web"}`, true, &model.Install{By: "swarm", Project: "blog", Service: "blog_web"}},
		"run":           {`{"maintainer":"x"}`, true, &model.Install{By: "run"}},
		"not all shown": {`{}`, false, nil},
	} {
		var l HomeLabels
		if err := json.Unmarshal([]byte(x.labels), &l); err != nil {
			t.Fatal(err)
		}
		home, in := l.Split(x.whole)
		if home != nil || !reflect.DeepEqual(in, x.want) {
			t.Errorf("%s: %v, %+v, want %+v", name, home, in, x.want)
		}
	}
	home, _ := HomeLabels{"homepage.name": "Web", labelProject: "demo"}.Split(true)
	if len(home) != 1 || home["homepage.name"] != "Web" {
		t.Errorf("home labels = %v", home)
	}
}
