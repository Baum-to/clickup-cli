package comment

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/triptechtravel/clickup-cli/internal/apiv2"
	"github.com/triptechtravel/clickup-cli/internal/prompter"
	"github.com/triptechtravel/clickup-cli/pkg/cmdutil"
)

type replyOptions struct {
	factory   *cmdutil.Factory
	commentID string
	body      string
	editor    bool
	plain     bool
}

// NewCmdReply returns the "comment reply" command.
func NewCmdReply(f *cmdutil.Factory) *cobra.Command {
	opts := &replyOptions{
		factory: f,
	}

	cmd := &cobra.Command{
		Use:   "reply <comment-id> [BODY]",
		Short: "Reply to a comment thread",
		Long: `Reply to an existing comment on a ClickUp task, creating a threaded reply.

Use 'clickup comment list <task> --json' to find comment IDs.
Use @username in the body to @mention workspace members. Markdown is posted as
ClickUp formatting, as for 'comment add'; --plain posts the body as typed.`,
		Example: `  # Reply to a specific comment
  clickup comment reply 90160175975219 "Yes, that's confirmed"

  # Reply with @mentions
  clickup comment reply 90160175975219 "@Michelle confirmed, BookEasy only"

  # Open editor to compose the reply
  clickup comment reply 90160175975219 --editor`,
		Args:              cobra.RangeArgs(1, 2),
		PersistentPreRunE: cmdutil.NeedsAuth(f),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.commentID = args[0]
			if len(args) >= 2 {
				opts.body = args[1]
			}
			return replyRun(opts)
		},
	}

	cmd.Flags().BoolVarP(&opts.editor, "editor", "e", false, "Open editor to compose reply body")
	cmd.Flags().BoolVar(&opts.plain, "plain", false, "Post the body as typed, without Markdown formatting")

	return cmd
}

func replyRun(opts *replyOptions) error {
	ios := opts.factory.IOStreams
	cs := ios.ColorScheme()

	// Resolve reply body.
	body := opts.body
	if body == "" || opts.editor {
		p := prompter.New(ios)
		var err error
		body, err = p.Editor("Reply body", body, "*.md")
		if err != nil {
			return fmt.Errorf("editor failed: %w", err)
		}
	}

	if body == "" {
		return fmt.Errorf("reply body cannot be empty")
	}

	client, err := opts.factory.ApiClient()
	if err != nil {
		return err
	}

	replyPath := fmt.Sprintf("comment/%s/reply", opts.commentID)

	// Build reply payload: Markdown becomes ClickUp formatting and @mentions
	// become real ClickUp user tags.
	payload := buildPayload(opts.factory, client, body, opts.plain)

	// TODO: swap to generated wrapper — no generated POST function for
	// comment/{id}/reply exists, and the payload uses structured comment
	// blocks for formatting and @mentions (same issue as comment add).
	ctx := context.Background()
	if err = apiv2.Do(ctx, client, "POST", replyPath, payload, nil); err != nil {
		return fmt.Errorf("API request failed: %w", err)
	}

	fmt.Fprintf(ios.Out, "%s Reply added to comment %s\n", cs.Green("!"), cs.Bold(opts.commentID))

	return nil
}
