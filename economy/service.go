package economy

import (
	"errors"
	"sync"

	"github.com/QTTQ/nano-master/inventory"
)

var (
	// ErrPlayerIDRequired 表示玩家 ID 不能为空。
	ErrPlayerIDRequired = errors.New("player id is required")
	// ErrCurrencyIDRequired 表示货币 ID 不能为空。
	ErrCurrencyIDRequired = errors.New("currency id is required")
	// ErrInsufficientCurrency 表示当前可用余额不足。
	ErrInsufficientCurrency = errors.New("insufficient currency")
	// ErrInsufficientFrozenCurrency 表示冻结余额不足。
	ErrInsufficientFrozenCurrency = errors.New("insufficient frozen currency")
)

// Currency 表示一次货币发放。
type Currency struct {
	CurrencyID string `json:"currencyId"`
	Amount     int    `json:"amount"`
}

// Reward 表示一份统一奖励包。
// 它把货币和物品发放收敛到同一入口，方便副本、任务和邮件共用结算模型。
type Reward struct {
	Currencies []Currency            `json:"currencies,omitempty"`
	Items      []inventory.ItemStack `json:"items,omitempty"`
}

// Repository 定义经济服务的仓储替换点。
type Repository interface {
	Snapshot(playerID string) (map[string]int, error)
	SaveSnapshot(playerID string, snapshot map[string]int) error
}

// Service 提供货币与奖励结算的通用内存实现。
// 它只负责基础发放，不直接实现税率、扣费规则和复杂经济控制。
type Service struct {
	mu        sync.RWMutex
	wallets   map[string]map[string]int
	frozen    map[string]map[string]int
	loaded    map[string]bool
	repo      Repository
	inventory *inventory.Service
}

// New 创建经济服务。
func New(inv *inventory.Service) *Service {
	return NewWithRepository(inv, nil)
}

// NewWithRepository 创建带仓储挂点的经济服务。
func NewWithRepository(inv *inventory.Service, repo Repository) *Service {
	return &Service{
		wallets:   map[string]map[string]int{},
		frozen:    map[string]map[string]int{},
		loaded:    map[string]bool{},
		repo:      repo,
		inventory: inv,
	}
}

// GrantCurrency 给玩家发放一笔货币。
func (s *Service) GrantCurrency(playerID, currencyID string, amount int) error {
	if playerID == "" {
		return ErrPlayerIDRequired
	}
	if currencyID == "" {
		return ErrCurrencyIDRequired
	}
	if amount <= 0 {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	wallet := s.ensureWalletLocked(playerID)
	wallet[currencyID] += amount
	return s.saveLocked(playerID)
}

// ApplyReward 发放一份统一奖励包。
func (s *Service) ApplyReward(playerID string, reward Reward) error {
	if playerID == "" {
		return ErrPlayerIDRequired
	}

	for _, currency := range reward.Currencies {
		if err := s.GrantCurrency(playerID, currency.CurrencyID, currency.Amount); err != nil {
			return err
		}
	}
	if s.inventory != nil && len(reward.Items) > 0 {
		if err := s.inventory.ApplyStacks(playerID, reward.Items); err != nil {
			return err
		}
	}
	return nil
}

// Balance 返回玩家某种货币的当前余额。
func (s *Service) Balance(playerID, currencyID string) int {
	if playerID == "" || currencyID == "" {
		return 0
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	return s.wallets[playerID][currencyID]
}

// FrozenBalance 返回玩家某种货币当前被冻结的余额。
func (s *Service) FrozenBalance(playerID, currencyID string) int {
	if playerID == "" || currencyID == "" {
		return 0
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	return s.frozen[playerID][currencyID]
}

// FreezeCurrency 把一笔可用余额转入冻结池。
func (s *Service) FreezeCurrency(playerID, currencyID string, amount int) error {
	if playerID == "" {
		return ErrPlayerIDRequired
	}
	if currencyID == "" {
		return ErrCurrencyIDRequired
	}
	if amount <= 0 {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	wallet := s.ensureWalletLocked(playerID)
	if wallet[currencyID] < amount {
		return ErrInsufficientCurrency
	}
	wallet[currencyID] -= amount
	if wallet[currencyID] == 0 {
		delete(wallet, currencyID)
	}
	frozen := s.ensureFrozenLocked(playerID)
	frozen[currencyID] += amount
	return s.saveLocked(playerID)
}

// ReleaseFrozenCurrency 把冻结余额退回可用余额。
func (s *Service) ReleaseFrozenCurrency(playerID, currencyID string, amount int) error {
	if playerID == "" {
		return ErrPlayerIDRequired
	}
	if currencyID == "" {
		return ErrCurrencyIDRequired
	}
	if amount <= 0 {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	frozen := s.ensureFrozenLocked(playerID)
	if frozen[currencyID] < amount {
		return ErrInsufficientFrozenCurrency
	}
	frozen[currencyID] -= amount
	if frozen[currencyID] == 0 {
		delete(frozen, currencyID)
	}
	wallet := s.ensureWalletLocked(playerID)
	wallet[currencyID] += amount
	return s.saveLocked(playerID)
}

// ConsumeFrozenCurrency 从冻结池中正式扣除一笔余额。
func (s *Service) ConsumeFrozenCurrency(playerID, currencyID string, amount int) error {
	if playerID == "" {
		return ErrPlayerIDRequired
	}
	if currencyID == "" {
		return ErrCurrencyIDRequired
	}
	if amount <= 0 {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	frozen := s.ensureFrozenLocked(playerID)
	if frozen[currencyID] < amount {
		return ErrInsufficientFrozenCurrency
	}
	frozen[currencyID] -= amount
	if frozen[currencyID] == 0 {
		delete(frozen, currencyID)
	}
	return s.saveLocked(playerID)
}

// RestoreSnapshot 以快照为权威覆盖玩家钱包。
// 恢复必须幂等：同一份快照重复恢复不能累加余额，快照里没有的币种要清零。
// 冻结池属于会话内交易状态，不在整体快照里，这里保持不动。
func (s *Service) RestoreSnapshot(playerID string, snapshot map[string]int) error {
	if playerID == "" {
		return ErrPlayerIDRequired
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoadedLocked(playerID); err != nil {
		return err
	}
	wallet := make(map[string]int, len(snapshot))
	for currencyID, amount := range snapshot {
		if currencyID == "" || amount <= 0 {
			continue
		}
		wallet[currencyID] = amount
	}
	s.wallets[playerID] = wallet
	return s.saveLocked(playerID)
}

// Snapshot 返回玩家当前钱包快照。
func (s *Service) Snapshot(playerID string) map[string]int {
	if playerID == "" {
		return map[string]int{}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.ensureLoadedLocked(playerID)
	return cloneSnapshot(s.wallets[playerID])
}

func (s *Service) ensureLoadedLocked(playerID string) error {
	if s.loaded[playerID] {
		return nil
	}
	if s.repo == nil {
		s.wallets[playerID] = map[string]int{}
		s.loaded[playerID] = true
		return nil
	}

	snapshot, err := s.repo.Snapshot(playerID)
	if err != nil {
		return err
	}
	s.wallets[playerID] = cloneSnapshot(snapshot)
	s.loaded[playerID] = true
	return nil
}

func (s *Service) saveLocked(playerID string) error {
	if s.repo == nil {
		return nil
	}
	return s.repo.SaveSnapshot(playerID, cloneSnapshot(s.wallets[playerID]))
}

func (s *Service) ensureWalletLocked(playerID string) map[string]int {
	wallet := s.wallets[playerID]
	if wallet == nil {
		wallet = map[string]int{}
		s.wallets[playerID] = wallet
	}
	return wallet
}

func (s *Service) ensureFrozenLocked(playerID string) map[string]int {
	frozen := s.frozen[playerID]
	if frozen == nil {
		frozen = map[string]int{}
		s.frozen[playerID] = frozen
	}
	return frozen
}

func cloneSnapshot(snapshot map[string]int) map[string]int {
	if len(snapshot) == 0 {
		return map[string]int{}
	}
	out := make(map[string]int, len(snapshot))
	for key, value := range snapshot {
		out[key] = value
	}
	return out
}
