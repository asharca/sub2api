//go:build unit

package handler

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// turnAdmissionAccountRepo backs the fork's fail-closed pre-send OpenAI turn
// admission for harnesses that otherwise schedule from a snapshot without an
// account repository. Production services always read the latest account
// state before sending, so delegated pool attempts need it in tests too.
type turnAdmissionAccountRepo struct {
	service.AccountRepository
	accounts []*service.Account
}

func newTurnAdmissionAccountRepo(accounts ...*service.Account) *turnAdmissionAccountRepo {
	return &turnAdmissionAccountRepo{accounts: accounts}
}

func (r *turnAdmissionAccountRepo) GetByID(_ context.Context, id int64) (*service.Account, error) {
	for _, account := range r.accounts {
		if account != nil && account.ID == id {
			copied := *account
			return &copied, nil
		}
	}
	return nil, service.ErrAccountNotFound
}

func (r *turnAdmissionAccountRepo) GetOpenAITurnAdmission(ctx context.Context, id int64) (*service.Account, *service.Account, error) {
	account, err := r.GetByID(ctx, id)
	return account, nil, err
}
