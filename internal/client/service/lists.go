package service

import (
	"context"

	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
)

// ListService exposes custom list CRUD to the WebView.
type ListService struct {
	store    *store.Store
	onMutate MutationNotifier
}

// NewListService constructs a ListService backed by the local SQLite store.
func NewListService(st *store.Store, onMutate MutationNotifier) *ListService {
	return &ListService{store: st, onMutate: onMutate}
}

// List returns all active custom lists.
func (s *ListService) List(ctx context.Context) ([]domain.List, error) {
	return s.store.ListLists(ctx)
}

// Create adds a custom list.
func (s *ListService) Create(ctx context.Context, in store.ListInput) (domain.List, error) {
	list, err := s.store.CreateList(ctx, in)
	if err != nil {
		return domain.List{}, err
	}
	emitDataChanged("lists", s.onMutate)
	return list, nil
}

// Update modifies a custom list.
func (s *ListService) Update(ctx context.Context, id string, in store.ListInput) (domain.List, error) {
	list, err := s.store.UpdateList(ctx, id, in)
	if err != nil {
		return domain.List{}, err
	}
	emitDataChanged("lists", s.onMutate)
	return list, nil
}

// Delete soft-deletes a custom list and returns its tasks to Inbox.
func (s *ListService) Delete(ctx context.Context, id string) error {
	if err := s.store.DeleteList(ctx, id); err != nil {
		return err
	}
	emitDataChanged("lists", s.onMutate)
	return nil
}
