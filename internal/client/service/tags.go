package service

import (
	"context"
	"errors"
	"strings"

	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
)

// TagService exposes tag CRUD to the WebView.
type TagService struct {
	store    *store.Store
	onMutate MutationNotifier
}

// NewTagService constructs a TagService backed by the local SQLite store.
func NewTagService(st *store.Store, onMutate MutationNotifier) *TagService {
	return &TagService{store: st, onMutate: onMutate}
}

// List returns all active tags.
func (s *TagService) List(ctx context.Context) ([]domain.Tag, error) {
	return s.store.ListTags(ctx)
}

// Create adds a tag or returns an existing case-insensitive match.
func (s *TagService) Create(ctx context.Context, in store.TagInput) (domain.Tag, error) {
	tag, err := s.store.CreateTag(ctx, in)
	if err != nil {
		return domain.Tag{}, err
	}
	emitDataChanged("tags", s.onMutate)
	return tag, nil
}

// Update renames or recolors a tag.
func (s *TagService) Update(ctx context.Context, id string, in store.TagInput) (domain.Tag, error) {
	tag, err := s.store.UpdateTag(ctx, id, in)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return domain.Tag{}, errors.New("标签名称已存在")
		}
		return domain.Tag{}, err
	}
	emitDataChanged("tags", s.onMutate)
	return tag, nil
}

// Delete soft-deletes a tag and its task associations.
func (s *TagService) Delete(ctx context.Context, id string) error {
	if err := s.store.DeleteTag(ctx, id); err != nil {
		return err
	}
	emitDataChanged("tags", s.onMutate)
	return nil
}
