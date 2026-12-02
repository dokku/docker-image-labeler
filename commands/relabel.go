package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/buildpacks/imgutil/local"
	cerrdefs "github.com/containerd/errdefs"
	"github.com/josegonzalez/cli-skeleton/command"
	"github.com/moby/moby/api/types/image"
	dockercli "github.com/moby/moby/client"
	"github.com/posener/complete"
	flag "github.com/spf13/pflag"
)

type RelabelCommand struct {
	command.Meta

	addLabels    []string
	removeLabels []string
}

func (c *RelabelCommand) Name() string {
	return "relabel"
}

func (c *RelabelCommand) Synopsis() string {
	return "Re-labels a docker image"
}

func (c *RelabelCommand) Help() string {
	return command.CommandHelp(c)
}

func (c *RelabelCommand) Examples() []command.Example {
	return []command.Example{
		{
			Description: "Add a label",
			Command:     fmt.Sprintf("%s %s --label=label.key=label.value docker/image:latest", c.AppName(), c.Name()),
		},
		{
			Description: "Remove a label",
			Command:     fmt.Sprintf("%s %s --remove-label=label.key=label.value docker/image:latest", c.AppName(), c.Name()),
		},
		{
			Description: "Add and remove a label",
			Command:     fmt.Sprintf("%s %s --label=new=value --remove-label=old=value docker/image:latest", c.AppName(), c.Name()),
		},
	}
}

func (c *RelabelCommand) Arguments() []command.Argument {
	args := []command.Argument{}
	args = append(args, command.Argument{
		Name:        "image-name",
		Description: "name of image to manipulate",
		Optional:    false,
		Type:        command.ArgumentString,
	})
	return args
}

func (c *RelabelCommand) AutocompleteArgs() complete.Predictor {
	return complete.PredictNothing
}

func (c *RelabelCommand) FlagSet() *flag.FlagSet {
	f := c.Meta.FlagSet(c.Name(), command.FlagSetClient)
	f.StringSliceVar(&c.addLabels, "label", []string{}, "set of labels to add")
	f.StringSliceVar(&c.removeLabels, "remove-label", []string{}, "set of labels to remove")
	return f
}

func (c *RelabelCommand) AutocompleteFlags() complete.Flags {
	return command.MergeAutocompleteFlags(
		c.Meta.AutocompleteFlags(command.FlagSetClient),
		complete.Flags{
			"--label":        complete.PredictAnything,
			"--remove-label": complete.PredictAnything,
		},
	)
}

func (c *RelabelCommand) Run(args []string) int {
	return command.Execute(c, args, func(arguments map[string]command.Argument) error {
		return c.run(arguments)
	})
}

func (c *RelabelCommand) run(arguments map[string]command.Argument) error {
	imageName := arguments["image-name"].StringValue()

	if len(c.addLabels) == 0 && len(c.removeLabels) == 0 {
		return errors.New("No labels specified")
	}

	dockerClient, err := dockercli.NewClientWithOpts(
		dockercli.FromEnv,
		dockercli.WithAPIVersionNegotiation(),
	)
	if err != nil {
		return fmt.Errorf("Failed to create docker client: %s", err.Error())
	}

	if _, err = dockerClient.ImageInspect(context.Background(), imageName); err != nil {
		if cerrdefs.IsNotFound(err) {
			return fmt.Errorf("Failed to fetch image id: %s", err.Error())
		}
	}

	img, err := local.NewImage(imageName, dockerClient, local.FromBaseImage(imageName))
	if err != nil {
		return fmt.Errorf("Failed to create docker client: %s", err.Error())
	}

	originalImageID, err := img.Identifier()
	if err != nil {
		return fmt.Errorf("Failed to fetch image id: %s", err.Error())
	}

	inspect, err := dockerClient.ImageInspect(context.Background(), originalImageID.String())
	if err != nil {
		return fmt.Errorf("Failed to inspect the source image: %s", err.Error())
	}

	repoTags := inspect.RepoTags

	appendLabels, err := parseNewLabels(c.addLabels)
	if err != nil {
		return fmt.Errorf("Failed to parse new labels: %s", err.Error())
	}

	alternateTagsLabel := "com.dokku.docker-image-labeler/alternate-tags"
	alternateTagValue, err := fetchTags(inspect.InspectResponse, alternateTagsLabel)
	if len(alternateTagValue) > 0 {
		appendLabels[alternateTagsLabel] = alternateTagValue
	}

	removed, err := removeImageLabels(img, c.removeLabels)
	if err != nil {
		return fmt.Errorf("Failed removing labels: %s", err.Error())
	}

	added, err := addImageLabels(img, appendLabels)
	if err != nil {
		return fmt.Errorf("Failed removing labels: %s", err.Error())
	}

	if !removed && !added {
		return nil
	}

	if err := img.Save(); err != nil {
		return fmt.Errorf("Failed to save image: %s", err.Error())
	}

	newImageID, err := img.Identifier()
	if err != nil {
		return fmt.Errorf("Failed to fetch image id: %s", err.Error())
	}

	if newImageID == originalImageID {
		return fmt.Errorf("New and old image have the same identifier: %s", newImageID)
	}

	if len(repoTags) > 1 {
		return nil
	}

	if len(repoTags) == 1 && repoTags[0] != imageName {
		return nil
	}

	options := dockercli.ImageRemoveOptions{
		Force:         false,
		PruneChildren: false,
	}

	if _, err := dockerClient.ImageRemove(context.Background(), originalImageID.String(), options); err != nil {
		if cerrdefs.IsConflict(err) {
			c.Ui.Error(fmt.Sprintf("Warning: Failed to delete old image: %s", err.Error()))
			return nil
		}
		return fmt.Errorf("Failed to delete old image: %s", err.Error())
	}

	return nil
}

func removeImageLabels(img *local.Image, labels []string) (bool, error) {
	modified := false
	for _, label := range labels {
		existingValue, err := img.Label(label)
		if err != nil {
			return modified, fmt.Errorf("Error fetching label %s (%s)\n", label, err.Error())
		}

		if existingValue == "" {
			continue
		}

		modified = true
		if err := img.RemoveLabel(label); err != nil {
			return modified, fmt.Errorf("Error removing label %s (%s)\n", label, err.Error())
		}
	}

	return modified, nil
}

func addImageLabels(img *local.Image, labels map[string]string) (bool, error) {
	modified := false
	for key, value := range labels {
		existingValue, err := img.Label(key)
		if err != nil {
			return modified, fmt.Errorf("Error fetching label %s (%s)\n", key, err.Error())
		}

		if existingValue == value {
			continue
		}

		modified = true
		if err := img.SetLabel(key, value); err != nil {
			return modified, fmt.Errorf("Error setting label %s=%s (%s)\n", key, value, err.Error())
		}
	}

	return modified, nil
}

func parseNewLabels(labels []string) (map[string]string, error) {
	m := map[string]string{}
	for _, label := range labels {
		parts := strings.SplitN(label, "=", 2)
		key := parts[0]
		value := ""
		if len(parts) == 2 {
			value = parts[1]
		}

		if len(key) == 0 {
			return m, errors.New("Invalid label specified")
		}

		m[key] = value
	}

	return m, nil
}

func fetchTags(inspect image.InspectResponse, label string) (string, error) {
	if len(inspect.RepoTags) == 0 {
		return "", nil
	}

	tags := inspect.RepoTags
	if inspect.Config != nil {
		if s, ok := inspect.Config.Labels[label]; ok {
			var existingTags []string
			if err := json.Unmarshal([]byte(s), &existingTags); err != nil {
				return "", err
			}

			tags = append(tags, existingTags...)
		}
	}

	tags = unique(tags)
	originalRepoTags, err := json.Marshal(tags)
	if err != nil {
		return "", fmt.Errorf("Failed to encode image's original tags as JSON (%s)\n", err.Error())
	}
	return string(originalRepoTags), nil
}

func unique(intSlice []string) []string {
	keys := make(map[string]bool)
	list := []string{}
	for _, entry := range intSlice {
		if _, value := keys[entry]; !value {
			keys[entry] = true
			list = append(list, entry)
		}
	}
	return list
}
