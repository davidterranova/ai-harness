package dispatch

import (
	"context"
	"regexp"
	"strings"
)

// refusedTag marks the engine's reply to a command it refused: one that changed nothing (O-6). The
// outcome counts read it (CommandReplies); a reply without it counts as acted on.
const refusedTag = "<!-- ai-harness:refused -->"

// anyRefused finds the refusal marker, which only the engine writes: neutralise breaks it in other text.
var anyRefused = regexp.MustCompile(`(?i)ai-harness:refused`)

// refusal is body with the refusal marker.
func refusal(body string) string { return body + "\n\n" + refusedTag }

// refuse answers a command that changed nothing: the reply carries the refusal marker. Every path
// that refuses a command goes through it, declineOnce or refuseLine.
func (s *Service) refuse(ctx context.Context, number int64, cmd Command, body string) error {
	_, err := s.T.Comment(ctx, number, replyBody(cmd, refusal(body)))
	return err
}

// refuseLine answers a command in a line comment that changed nothing, with the refusal marker.
func (s *Service) refuseLine(ctx context.Context, number int64, cmd Command, body string) error {
	_, err := s.postLine(ctx, number, cmd, refusal(body))
	return err
}

// stripRefused removes the refusal marker from a comment.
func stripRefused(s string) string { return strings.ReplaceAll(s, refusedTag, "") }
