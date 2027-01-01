package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
)

// resolveListID resolves a CLI --list value to a canonical active list ID.
// Resolution order: exact list ID first, then unique case-insensitive list name.
func resolveListID(ctx context.Context, st *store.Store, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	lists, err := st.ListLists(ctx)
	if err != nil {
		return "", err
	}
	for _, l := range lists {
		if l.ID == trimmed {
			return l.ID, nil
		}
	}
	var matches []domain.List
	for _, l := range lists {
		if strings.EqualFold(l.Name, trimmed) {
			matches = append(matches, l)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0].ID, nil
	case 0:
		return "", &cliError{
			exitCode: exitNotFound,
			code:     "not_found",
			message:  fmt.Sprintf("list %q not found", trimmed),
			hint:     "Run `tickgo lists` to see available lists and IDs.",
		}
	default:
		candidates := make([]string, 0, len(matches))
		for _, m := range matches {
			candidates = append(candidates, fmt.Sprintf("%s (%s)", m.ID, m.Name))
		}
		return "", &cliError{
			exitCode: exitUsage,
			code:     "ambiguous_list_name",
			message:  fmt.Sprintf("list name %q matches %d lists: %s", trimmed, len(matches), strings.Join(candidates, ", ")),
			hint:     "Pass an exact list ID from `tickgo lists` instead.",
		}
	}
}

func resolveOptionalListID(ctx context.Context, st *store.Store, raw string) (*string, error) {
	resolved, err := resolveListID(ctx, st, raw)
	if err != nil || resolved == "" {
		return nil, err
	}
	return &resolved, nil
}
