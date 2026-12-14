package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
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
	if !filepath.IsAbs(target.WorkingDirectory) || target.ConfigFiles == "" {
		return dockerProject{}, false
	}
	project := dockerProject{Directory: target.WorkingDirectory, Files: strings.Split(target.ConfigFiles, ",")}
	for _, root := range config.projectRoots {
		if composeProjectWithin(root, project) {
			return project, true
		}
	}
	return dockerProject{}, false
}

func composeProjectWithin(root string, project dockerProject) bool {
	if !composePathWithin(root, project.Directory) {
		return false
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	for index, path := range append([]string{project.Directory}, project.Files...) {
		if !filepath.IsAbs(path) || !composePathWithin(root, path) {
			return false
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || !composePathWithin(resolvedRoot, resolved) {
			return false
		}
		info, err := os.Stat(resolved)
		if err != nil || (index == 0 && !info.IsDir()) || (index != 0 && !info.Mode().IsRegular()) {
			return false
		}
	}
	return true
}

func (config dockerDeployment) redeploy(ctx context.Context, target dockerContainer, stack bool, report func(string)) error {
	report("Reading the Compose configuration…")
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
	report("Checking existing containers and mounts…")
	replicas, err := config.redeployTargets(ctx, target, model, stack, nil)
	if err != nil {
		return err
	}
	names := slices.Sorted(maps.Keys(replicas))
	for _, name := range names {
		if err := config.prepareComposeImage(ctx, project.Directory, name, model.Services[name], composeArgs, report); err != nil {
			return err
		}
	}
	report("Checking volumes on the prepared images…")
	prepared := make(map[string]map[string]json.RawMessage)
	for _, name := range names {
		image := model.Services[name].Image
		if image == "" {
			image = target.Project + "-" + name
		}
		volumes, err := config.composeImageVolumes(ctx, image)
		if err != nil {
			return err
		}
		prepared[name] = volumes
	}
	report("Rechecking the Compose configuration, containers, and mounts…")
	currentModel, _, err := config.run(ctx, project.Directory, composeArgs("config", "--format", "json")...)
	if err != nil || strings.TrimSpace(string(currentModel)) != strings.TrimSpace(string(raw)) {
		return errors.New("Compose configuration changed while preparing the image. Try again.")
	}
	current, err := config.redeployTargets(ctx, target, model, stack, prepared)
	if err != nil {
		return err
	}
	if !maps.EqualFunc(replicas, current, slices.Equal[[]string, string]) {
		return errors.New("Compose containers changed while preparing images. Refresh and try again.")
	}
	up := []string{"up", "-d", "--no-deps", "--force-recreate", "--no-build", "--pull", "never"}
	for _, name := range names {
		up = append(up, "--scale", name+"="+strconv.Itoa(len(replicas[name])))
	}
	up = append(up, "--")
	up = append(up, names...)
	report("Recreating containers and starting services…")
	if _, _, err := config.run(ctx, project.Directory, composeArgs(up...)...); err != nil {
		return errors.New("Compose could not finish redeploying. Check the refreshed container state and recent logs.")
	}
	return nil
}

func (config dockerDeployment) prepareComposeImage(ctx context.Context, directory, name string, service composeService, composeArgs func(...string) []string, report func(string)) error {
	var err error
	build := len(service.Build) != 0 && string(service.Build) != "null"
	if build {
		report("Building image for " + name + "…")
		_, _, err = config.run(ctx, directory, composeArgs("build", "--pull", "--", name)...)
	} else {
		if service.Image == "" {
			return errors.New("The Compose service has no image")
		}
		report("Pulling image for " + name + "…")
		_, _, err = config.run(ctx, directory, composeArgs("pull", "--policy", "always", "--", name)...)
	}
	if err != nil {
		return errors.New("Image preparation failed. Existing containers were left in place.")
	}
	return nil
}

func (config dockerDeployment) composeImageVolumes(ctx context.Context, image string) (map[string]json.RawMessage, error) {
	imageData, _, err := config.run(ctx, "", "image", "inspect", "--format", "{{json .Config.Volumes}}", "--", image)
	imageVolumes := make(map[string]json.RawMessage)
	if err != nil || json.Unmarshal(imageData, &imageVolumes) != nil {
		return nil, errors.New("Could not verify volumes on the prepared image")
	}
	if imageVolumes == nil {
		imageVolumes = make(map[string]json.RawMessage)
	}
	return imageVolumes, nil
}

func composeRedeployMembers(containers []dockerContainer, target dockerContainer, stack bool) (map[string][]string, error) {
	replicas := make(map[string][]string)
	found := false
	for _, member := range containers {
		if member.OneOff || member.Project != target.Project || (!stack && member.Service != target.Service) {
			continue
		}
		if !member.Redeploy || !dockerIDPattern.MatchString(member.ID) ||
			member.WorkingDirectory != target.WorkingDirectory || member.ConfigFiles != target.ConfigFiles {
			return nil, errors.New("A container’s Compose source does not match")
		}
		found = found || member.ID == target.ID
		replicas[member.Service] = append(replicas[member.Service], member.ID)
	}
	if !found {
		return nil, errors.New("The selected container changed. Refresh and try again.")
	}
	for _, ids := range replicas {
		slices.Sort(ids)
	}
	return replicas, nil
}

func (config dockerDeployment) redeployTargets(ctx context.Context, target dockerContainer, model composeModel, stack bool, prepared map[string]map[string]json.RawMessage) (map[string][]string, error) {
	containers, err := config.containers(ctx)
	if err != nil {
		return nil, errors.New("Could not recheck the Compose containers")
	}
	replicas, err := composeRedeployMembers(containers, target, stack)
	if err != nil {
		return nil, err
	}
	for name, ids := range replicas {
		service, exists := model.Services[name]
		if !exists {
			return nil, errors.New("A deployed service is missing from the configured Compose project")
		}
		volumes, ready := prepared[name]
		if prepared != nil && !ready {
			return nil, errors.New("Compose services changed while preparing images. Refresh and try again.")
		}
		data, _, err := config.run(ctx, "", append([]string{"container", "inspect", "--"}, ids...)...)
		var inspected []dockerInspection
		if err != nil || json.Unmarshal(data, &inspected) != nil || len(inspected) != len(ids) {
			return nil, errors.New("Could not inspect every service replica")
		}
		for _, container := range inspected {
			if !composeMountsPreserved(model, service, container, volumes) {
				return nil, errors.New("Redeploy blocked because the Compose definition cannot preserve all existing mounts")
			}
		}
	}
	return replicas, nil
}
