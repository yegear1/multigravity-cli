package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/ye-dev/multigravity-cli/internal/profile"
)

var skillsPluginFlag bool

var skillsCmd = &cobra.Command{
	Use:   "skills <status|share|isolate|enable|disable> <profile> [name]",
	Short: "Manage AI skills and plugins for a profile",
	Args:  cobra.RangeArgs(2, 3),
	RunE: func(cmd *cobra.Command, args []string) error {
		action := args[0]
		profName := args[1]

		if action == "enable" || action == "disable" {
			if len(args) != 3 {
				return fmt.Errorf("usage: multigravity skills %s <profile> <name> [--plugin]", action)
			}
			itemName := args[2]
			isPlugin, _ := cmd.Flags().GetBool("plugin")
			kind := "skills"
			label := "Skill"
			if isPlugin {
				kind = "plugins"
				label = "Plugin"
			}
			enabled := action == "enable"
			if _, err := profile.SetToolbeltItemEnabled(profName, kind, itemName, enabled); err != nil {
				return err
			}
			state := "disabled"
			if enabled {
				state = "enabled"
			}
			cmd.Printf("%s %q %s for profile %q.\n", label, itemName, state, profName)
			return nil
		}

		if len(args) != 2 {
			return fmt.Errorf("usage: multigravity skills <status|share|isolate> <profile>")
		}

		switch action {
		case "status":
			msg, err := profile.SkillsStatus(profName)
			if err != nil {
				return err
			}
			cmd.Println(msg)
			return nil
		case "share":
			msgs, err := profile.SkillsShare(profName)
			if err != nil {
				return err
			}
			for _, m := range msgs {
				cmd.Println(m)
			}
			return nil
		case "isolate":
			msgs, err := profile.SkillsIsolate(profName)
			if err != nil {
				return err
			}
			for _, m := range msgs {
				cmd.Println(m)
			}
			return nil
		default:
			return fmt.Errorf("usage: multigravity skills <status|share|isolate> <profile> or multigravity skills <enable|disable> <profile> <name> [--plugin]")
		}
	},
}

func init() {
	skillsCmd.Flags().BoolVar(&skillsPluginFlag, "plugin", false, "Target a plugin instead of a skill (with enable/disable)")
}


