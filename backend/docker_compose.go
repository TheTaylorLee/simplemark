package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type composeMount struct {
	Type, Source, Target string
	ReadOnly             bool `json:"read_only"`
}

type composeService struct {
	Image   string
	Build   json.RawMessage
	Volumes []composeMount
}

type composeModel struct {
	Services map[string]composeService
	Volumes  map[string]struct{ Name string }
}

type dockerInspection struct {
	Config struct{ Volumes map[string]json.RawMessage }
	Mounts []struct {
		Type, Name, Source, Destination string
		RW                              bool
	}
}

func composeMountsPreserved(model composeModel, service composeService, container dockerInspection, preparedImageVolumes map[string]json.RawMessage) bool {
	expected := make(map[string]composeMount)
	for _, mount := range service.Volumes {
		expected[mount.Target] = mount
	}
	for _, mount := range container.Mounts {
		want, declared := expected[mount.Destination]
		if !declared {
			// Image-declared anonymous volumes are inherited by Compose.
			if _, imageVolume := container.Config.Volumes[mount.Destination]; !imageVolume || mount.Type != "volume" || !dockerIDPattern.MatchString(mount.Name) {
				return false
			}
			if _, retained := preparedImageVolumes[mount.Destination]; preparedImageVolumes != nil && !retained {
				return false
			}
			continue
		}
		if want.Type != mount.Type || want.ReadOnly == mount.RW {
			return false
		}
		switch want.Type {
		case "bind":
			if filepath.Clean(want.Source) != filepath.Clean(mount.Source) {
				return false
			}
		case "volume":
			if (want.Source == "" && !dockerIDPattern.MatchString(mount.Name)) ||
				(want.Source != "" && model.Volumes[want.Source].Name != mount.Name) {
				return false
			}
		case "tmpfs":
		default:
			return false
		}
		delete(expected, mount.Destination)
	}
	return len(expected) == 0
}

func composePathWithin(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func (config dockerDeployment) composeProject(target dockerContainer) (dockerProject, bool) {
	if !dockerNamePattern.MatchString(target.Project) {
		return dockerProject{}, false
	}
	if project, ok := config.projects[target.Project]; ok {
		return project, target.WorkingDirectory == project.Directory && target.ConfigFiles == strings.Join(project.Files, ",")
	}
	root := config.projectRoot
	if root == "" || !filepath.IsAbs(target.WorkingDirectory) || target.ConfigFiles == "" ||
		!composePathWithin(root, target.WorkingDirectory) {
		return dockerProject{}, false
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return dockerProject{}, false
	}
	project := dockerProject{Directory: target.WorkingDirectory, Files: strings.Split(target.ConfigFiles, ",")}
	for index, path := range append([]string{project.Directory}, project.Files...) {
		if !filepath.IsAbs(path) || !composePathWithin(root, path) {
			return dockerProject{}, false
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || !composePathWithin(resolvedRoot, resolved) {
			return dockerProject{}, false
		}
		info, err := os.Stat(resolved)
		if err != nil || (index == 0 && !info.IsDir()) || (index != 0 && !info.Mode().IsRegular()) {
			return dockerProject{}, false
		}
	}
	return project, true
}

func (config dockerDeployment) redeploy(ctx context.Context, target dockerContainer) error {
	project, ok := config.composeProject(target)
	if !ok {
		return errors.New("Configured Compose source is unavailable")
	}
	args := []string{"compose", "--project-name", target.Project, "--project-directory", project.Directory}
	for _, file := range project.Files {
		info, err := os.Stat(file)
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("Configured Compose source is unavailable")
		}
		args = append(args, "-f", file)
	}
	composeArgs := func(operation ...string) []string {
		return append(append([]string(nil), args...), operation...)
	}
	raw, _, err := config.run(ctx, project.Directory, composeArgs("config", "--format", "json")...)
	var model composeModel
	if err != nil || json.Unmarshal(raw, &model) != nil {
		return errors.New("Could not resolve the configured Compose project")
	}
	service, exists := model.Services[target.Service]
	if !exists {
		return errors.New("The service is missing from the configured Compose project")
	}
	replicas, err := config.redeployTargets(ctx, target, model, service, nil)
	if err != nil {
		return err
	}
	build := len(service.Build) != 0 && string(service.Build) != "null"
	if build {
		_, _, err = config.run(ctx, project.Directory, composeArgs("build", "--pull", "--", target.Service)...)
	} else {
		if service.Image == "" {
			return errors.New("The Compose service has no image")
		}
		_, _, err = config.run(ctx, project.Directory, composeArgs("pull", "--policy", "always", "--", target.Service)...)
	}
	if err != nil {
		return errors.New("Image preparation failed. Existing containers were left in place.")
	}
	currentModel, _, err := config.run(ctx, project.Directory, composeArgs("config", "--format", "json")...)
	if err != nil || strings.TrimSpace(string(currentModel)) != strings.TrimSpace(string(raw)) {
		return errors.New("Compose configuration changed while preparing the image. Try again.")
	}
	image := service.Image
	if image == "" {
		image = target.Project + "-" + target.Service
	}
	imageData, _, err := config.run(ctx, "", "image", "inspect", "--format", "{{json .Config.Volumes}}", "--", image)
	imageVolumes := make(map[string]json.RawMessage)
	if err != nil || json.Unmarshal(imageData, &imageVolumes) != nil {
		return errors.New("Could not verify volumes on the prepared image")
	}
	if imageVolumes == nil {
		imageVolumes = make(map[string]json.RawMessage)
	}
	currentReplicas, err := config.redeployTargets(ctx, target, model, service, imageVolumes)
	if err != nil {
		return err
	}
	if !slices.Equal(replicas, currentReplicas) {
		return errors.New("The service changed while preparing the image. Refresh and try again.")
	}
	_, _, err = config.run(ctx, project.Directory, composeArgs("up", "-d", "--no-deps", "--force-recreate",
		"--no-build", "--pull", "never", "--scale", target.Service+"="+strconv.Itoa(len(replicas)), "--", target.Service)...)
	if err != nil {
		return errors.New("Compose could not finish redeploying the service. Check the refreshed container state and recent logs.")
	}
	return nil
}

func (config dockerDeployment) redeployTargets(ctx context.Context, target dockerContainer, model composeModel, service composeService, imageVolumes map[string]json.RawMessage) ([]string, error) {
	containers, err := config.containers(ctx)
	if err != nil {
		return nil, errors.New("Could not recheck the Compose service")
	}
	var ids []string
	found := false
	for _, member := range containers {
		if member.OneOff || member.Project != target.Project || member.Service != target.Service {
			continue
		}
		if !member.Redeploy || !dockerIDPattern.MatchString(member.ID) {
			return nil, errors.New("A service replica’s Compose source does not match")
		}
		found = found || member.ID == target.ID
		ids = append(ids, member.ID)
	}
	if !found {
		return nil, errors.New("The selected container changed. Refresh and try again.")
	}
	data, _, err := config.run(ctx, "", append([]string{"container", "inspect", "--"}, ids...)...)
	var inspected []dockerInspection
	if err != nil || json.Unmarshal(data, &inspected) != nil || len(inspected) != len(ids) {
		return nil, errors.New("Could not inspect every service replica")
	}
	for _, container := range inspected {
		if !composeMountsPreserved(model, service, container, imageVolumes) {
			return nil, errors.New("Redeploy blocked because the Compose definition cannot preserve all existing mounts")
		}
	}
	return ids, nil
}
