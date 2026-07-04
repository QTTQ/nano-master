package trade_test

import (
	"errors"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/economy"
	"github.com/QTTQ/nano-masterai/inventory"
	"github.com/QTTQ/nano-masterai/trade"
)

type tradeArchiveStoreStub struct {
	saved []trade.ArchiveRecord
}

func (s *tradeArchiveStoreStub) SaveTradeArchive(record trade.ArchiveRecord) error {
	s.saved = append(s.saved, record)
	return nil
}

type tradeAuditTagStrategyStub struct {
	tags []string
}

func (s tradeAuditTagStrategyStub) BuildAuditTags(trade.ArchiveRecord) []string {
	return append([]string(nil), s.tags...)
}

func TestServiceOpenOfferConfirmAndCompleteTrade(t *testing.T) {
	svc := trade.New()

	session, err := svc.Open("hero-a", "hero-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if session.Status != trade.StatusOpen {
		t.Fatalf("expected open status, got %+v", session)
	}

	session, err = svc.Offer(session.ID, "hero-a", trade.Offer{
		Items:      []inventory.ItemStack{{ItemID: "potion", Quantity: 2}},
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 10}},
	})
	if err != nil {
		t.Fatalf("offer trade: %v", err)
	}
	if len(session.LeftOffer.Items) != 1 || session.LeftOffer.Items[0].Quantity != 2 {
		t.Fatalf("unexpected left offer: %+v", session.LeftOffer)
	}

	if _, err := svc.Confirm(session.ID, "hero-a"); err != nil {
		t.Fatalf("confirm a: %v", err)
	}
	session, err = svc.Confirm(session.ID, "hero-b")
	if err != nil {
		t.Fatalf("confirm b: %v", err)
	}
	if session.Status != trade.StatusCompleted || session.CompletedAt.IsZero() {
		t.Fatalf("expected completed trade, got %+v", session)
	}
}

func TestServiceOfferFreezesAssetsAndCancelRollsBack(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("hero-a", "potion", 3); err != nil {
		t.Fatalf("grant potion: %v", err)
	}
	if err := eco.GrantCurrency("hero-a", "gold", 20); err != nil {
		t.Fatalf("grant gold: %v", err)
	}

	svc := trade.NewWithAssets(inv, eco)
	session, err := svc.Open("hero-a", "hero-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}

	session, err = svc.Offer(session.ID, "hero-a", trade.Offer{
		Items:      []inventory.ItemStack{{ItemID: "potion", Quantity: 2}},
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 10}},
	})
	if err != nil {
		t.Fatalf("offer trade: %v", err)
	}
	if inv.Count("hero-a", "potion") != 1 {
		t.Fatalf("expected potion count 1 after freeze, got %d", inv.Count("hero-a", "potion"))
	}
	if eco.Balance("hero-a", "gold") != 10 {
		t.Fatalf("expected gold balance 10 after freeze, got %d", eco.Balance("hero-a", "gold"))
	}

	session, err = svc.Cancel(session.ID, "hero-a")
	if err != nil {
		t.Fatalf("cancel trade: %v", err)
	}
	if session.Status != trade.StatusCancelled {
		t.Fatalf("expected cancelled session, got %+v", session)
	}
	if inv.Count("hero-a", "potion") != 3 {
		t.Fatalf("expected potion rollback to 3, got %d", inv.Count("hero-a", "potion"))
	}
	if eco.Balance("hero-a", "gold") != 20 {
		t.Fatalf("expected gold rollback to 20, got %d", eco.Balance("hero-a", "gold"))
	}
}

func TestServiceCompleteTradeTransfersFrozenAssets(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("hero-a", "potion", 2); err != nil {
		t.Fatalf("grant hero-a potion: %v", err)
	}
	if err := eco.GrantCurrency("hero-a", "gold", 10); err != nil {
		t.Fatalf("grant hero-a gold: %v", err)
	}
	if err := inv.Grant("hero-b", "elixir", 1); err != nil {
		t.Fatalf("grant hero-b elixir: %v", err)
	}
	if err := eco.GrantCurrency("hero-b", "gold", 30); err != nil {
		t.Fatalf("grant hero-b gold: %v", err)
	}

	svc := trade.NewWithAssets(inv, eco)
	session, err := svc.Open("hero-a", "hero-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}

	session, err = svc.Offer(session.ID, "hero-a", trade.Offer{
		Items:      []inventory.ItemStack{{ItemID: "potion", Quantity: 2}},
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 10}},
	})
	if err != nil {
		t.Fatalf("offer hero-a: %v", err)
	}
	session, err = svc.Offer(session.ID, "hero-b", trade.Offer{
		Items:      []inventory.ItemStack{{ItemID: "elixir", Quantity: 1}},
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 15}},
	})
	if err != nil {
		t.Fatalf("offer hero-b: %v", err)
	}

	if _, err := svc.Confirm(session.ID, "hero-a"); err != nil {
		t.Fatalf("confirm hero-a: %v", err)
	}
	session, err = svc.Confirm(session.ID, "hero-b")
	if err != nil {
		t.Fatalf("confirm hero-b: %v", err)
	}

	if session.Status != trade.StatusCompleted {
		t.Fatalf("expected completed session, got %+v", session)
	}
	if inv.Count("hero-a", "elixir") != 1 {
		t.Fatalf("expected hero-a to receive elixir, got %d", inv.Count("hero-a", "elixir"))
	}
	if inv.Count("hero-b", "potion") != 2 {
		t.Fatalf("expected hero-b to receive potions, got %d", inv.Count("hero-b", "potion"))
	}
	if eco.Balance("hero-a", "gold") != 15 {
		t.Fatalf("expected hero-a gold 15 after settlement, got %d", eco.Balance("hero-a", "gold"))
	}
	if eco.Balance("hero-b", "gold") != 25 {
		t.Fatalf("expected hero-b gold 25 after settlement, got %d", eco.Balance("hero-b", "gold"))
	}
}

func TestServiceConfirmIsIdempotentAfterCompletion(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("hero-a", "potion", 1); err != nil {
		t.Fatalf("grant hero-a potion: %v", err)
	}
	if err := inv.Grant("hero-b", "elixir", 1); err != nil {
		t.Fatalf("grant hero-b elixir: %v", err)
	}

	svc := trade.NewWithAssets(inv, eco)
	session, err := svc.Open("hero-a", "hero-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := svc.Offer(session.ID, "hero-a", trade.Offer{
		Items: []inventory.ItemStack{{ItemID: "potion", Quantity: 1}},
	}); err != nil {
		t.Fatalf("offer hero-a: %v", err)
	}
	if _, err := svc.Offer(session.ID, "hero-b", trade.Offer{
		Items: []inventory.ItemStack{{ItemID: "elixir", Quantity: 1}},
	}); err != nil {
		t.Fatalf("offer hero-b: %v", err)
	}
	if _, err := svc.Confirm(session.ID, "hero-a"); err != nil {
		t.Fatalf("confirm hero-a: %v", err)
	}
	session, err = svc.Confirm(session.ID, "hero-b")
	if err != nil {
		t.Fatalf("confirm hero-b: %v", err)
	}
	if session.Status != trade.StatusCompleted {
		t.Fatalf("expected completed session, got %+v", session)
	}

	session, err = svc.Confirm(session.ID, "hero-a")
	if err != nil {
		t.Fatalf("repeat confirm after completion should be idempotent: %v", err)
	}
	if session.Status != trade.StatusCompleted {
		t.Fatalf("expected completed session after repeat confirm, got %+v", session)
	}
	if inv.Count("hero-a", "elixir") != 1 {
		t.Fatalf("expected hero-a elixir count stay 1, got %d", inv.Count("hero-a", "elixir"))
	}
	if inv.Count("hero-b", "potion") != 1 {
		t.Fatalf("expected hero-b potion count stay 1, got %d", inv.Count("hero-b", "potion"))
	}
}

func TestServiceOfferTracksFrozenOffersAndReplacement(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("hero-a", "potion", 3); err != nil {
		t.Fatalf("grant hero-a potion: %v", err)
	}
	if err := eco.GrantCurrency("hero-a", "gold", 20); err != nil {
		t.Fatalf("grant hero-a gold: %v", err)
	}

	svc := trade.NewWithAssets(inv, eco)
	session, err := svc.Open("hero-a", "hero-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}

	session, err = svc.Offer(session.ID, "hero-a", trade.Offer{
		Items:      []inventory.ItemStack{{ItemID: "potion", Quantity: 2}},
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 10}},
	})
	if err != nil {
		t.Fatalf("first offer: %v", err)
	}
	if len(session.LeftFrozenOffer.Items) != 1 || session.LeftFrozenOffer.Items[0].Quantity != 2 {
		t.Fatalf("expected frozen left offer after first offer, got %+v", session.LeftFrozenOffer)
	}
	if inv.FrozenCount("hero-a", "potion") != 2 || eco.FrozenBalance("hero-a", "gold") != 10 {
		t.Fatalf("expected first offer assets frozen, got potion=%d gold=%d", inv.FrozenCount("hero-a", "potion"), eco.FrozenBalance("hero-a", "gold"))
	}

	session, err = svc.Offer(session.ID, "hero-a", trade.Offer{
		Items:      []inventory.ItemStack{{ItemID: "potion", Quantity: 1}},
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 4}},
	})
	if err != nil {
		t.Fatalf("replace offer: %v", err)
	}
	if len(session.LeftFrozenOffer.Items) != 1 || session.LeftFrozenOffer.Items[0].Quantity != 1 {
		t.Fatalf("expected frozen left offer after replace, got %+v", session.LeftFrozenOffer)
	}
	if inv.Count("hero-a", "potion") != 2 || inv.FrozenCount("hero-a", "potion") != 1 {
		t.Fatalf("expected replace offer to release old frozen items and freeze new quantity")
	}
	if eco.Balance("hero-a", "gold") != 16 || eco.FrozenBalance("hero-a", "gold") != 4 {
		t.Fatalf("expected replace offer to release old frozen gold and freeze new amount")
	}
}

func TestServiceFailedOfferReplacementRestoresPreviousFrozenAssets(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("hero-a", "potion", 2); err != nil {
		t.Fatalf("grant hero-a potion: %v", err)
	}
	if err := eco.GrantCurrency("hero-a", "gold", 10); err != nil {
		t.Fatalf("grant hero-a gold: %v", err)
	}

	svc := trade.NewWithAssets(inv, eco)
	session, err := svc.Open("hero-a", "hero-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}

	session, err = svc.Offer(session.ID, "hero-a", trade.Offer{
		Items:      []inventory.ItemStack{{ItemID: "potion", Quantity: 1}},
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 3}},
	})
	if err != nil {
		t.Fatalf("first offer: %v", err)
	}

	_, err = svc.Offer(session.ID, "hero-a", trade.Offer{
		Items:      []inventory.ItemStack{{ItemID: "potion", Quantity: 3}},
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 12}},
	})
	if err == nil {
		t.Fatalf("expected replace offer with insufficient assets to fail")
	}

	if inv.Count("hero-a", "potion") != 1 || inv.FrozenCount("hero-a", "potion") != 1 {
		t.Fatalf("expected previous frozen potion state restored after failed replace")
	}
	if eco.Balance("hero-a", "gold") != 7 || eco.FrozenBalance("hero-a", "gold") != 3 {
		t.Fatalf("expected previous frozen gold state restored after failed replace")
	}

	session, err = svc.Confirm(session.ID, "hero-a")
	if err != nil {
		t.Fatalf("confirm existing session after failed replace: %v", err)
	}
	if len(session.LeftFrozenOffer.Items) != 1 || session.LeftFrozenOffer.Items[0].Quantity != 1 {
		t.Fatalf("expected previous frozen offer to remain visible after failed replace, got %+v", session.LeftFrozenOffer)
	}
}

func TestServiceConfirmCreatesStructuredSettlementResult(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("hero-a", "potion", 2); err != nil {
		t.Fatalf("grant hero-a potion: %v", err)
	}
	if err := eco.GrantCurrency("hero-a", "gold", 10); err != nil {
		t.Fatalf("grant hero-a gold: %v", err)
	}
	if err := inv.Grant("hero-b", "elixir", 1); err != nil {
		t.Fatalf("grant hero-b elixir: %v", err)
	}
	if err := eco.GrantCurrency("hero-b", "gold", 15); err != nil {
		t.Fatalf("grant hero-b gold: %v", err)
	}

	svc := trade.NewWithAssets(inv, eco)
	session, err := svc.Open("hero-a", "hero-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := svc.Offer(session.ID, "hero-a", trade.Offer{
		Items:      []inventory.ItemStack{{ItemID: "potion", Quantity: 2}},
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 10}},
	}); err != nil {
		t.Fatalf("offer hero-a: %v", err)
	}
	if _, err := svc.Offer(session.ID, "hero-b", trade.Offer{
		Items:      []inventory.ItemStack{{ItemID: "elixir", Quantity: 1}},
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 5}},
	}); err != nil {
		t.Fatalf("offer hero-b: %v", err)
	}

	session, err = svc.Confirm(session.ID, "hero-a")
	if err != nil {
		t.Fatalf("confirm hero-a: %v", err)
	}
	if session.Settlement != nil {
		t.Fatalf("expected no settlement before both players confirm, got %+v", session.Settlement)
	}

	session, err = svc.Confirm(session.ID, "hero-b")
	if err != nil {
		t.Fatalf("confirm hero-b: %v", err)
	}
	if session.Settlement == nil {
		t.Fatalf("expected settlement after both players confirm")
	}
	if session.Settlement.CompletedAt.IsZero() {
		t.Fatalf("expected settlement completed time")
	}
	if len(session.Settlement.LeftToRight.Items) != 1 || session.Settlement.LeftToRight.Items[0].ItemID != "potion" {
		t.Fatalf("expected structured left-to-right settlement, got %+v", session.Settlement)
	}
	if len(session.Settlement.RightToLeft.Items) != 1 || session.Settlement.RightToLeft.Items[0].ItemID != "elixir" {
		t.Fatalf("expected structured right-to-left settlement, got %+v", session.Settlement)
	}
	if len(session.LeftFrozenOffer.Items) != 0 || len(session.RightFrozenOffer.Items) != 0 {
		t.Fatalf("expected frozen offers to clear after settlement, got left=%+v right=%+v", session.LeftFrozenOffer, session.RightFrozenOffer)
	}
}

func TestServiceCloseExpiredRestoresFrozenAssets(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("hero-expire-a", "potion", 2); err != nil {
		t.Fatalf("grant hero-expire-a potion: %v", err)
	}
	if err := eco.GrantCurrency("hero-expire-a", "gold", 10); err != nil {
		t.Fatalf("grant hero-expire-a gold: %v", err)
	}

	svc := trade.NewWithAssets(inv, eco)
	svc.SetSessionTTL(time.Second)
	session, err := svc.Open("hero-expire-a", "hero-expire-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := svc.Offer(session.ID, "hero-expire-a", trade.Offer{
		Items:      []inventory.ItemStack{{ItemID: "potion", Quantity: 2}},
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 10}},
	}); err != nil {
		t.Fatalf("offer hero-expire-a: %v", err)
	}

	expired, err := svc.CloseExpired(time.Now().Add(2 * time.Second))
	if err != nil {
		t.Fatalf("close expired trades: %v", err)
	}
	if len(expired) != 1 {
		t.Fatalf("expected 1 expired trade, got %d", len(expired))
	}
	if expired[0].Status != trade.StatusExpired {
		t.Fatalf("expected expired trade status, got %+v", expired[0])
	}
	if inv.Count("hero-expire-a", "potion") != 2 || inv.FrozenCount("hero-expire-a", "potion") != 0 {
		t.Fatalf("expected potion assets restored after expiration")
	}
	if eco.Balance("hero-expire-a", "gold") != 10 || eco.FrozenBalance("hero-expire-a", "gold") != 0 {
		t.Fatalf("expected gold assets restored after expiration")
	}
}

func TestServiceRejectClosesSessionAndBlocksLaterConfirm(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("hero-reject-a", "potion", 1); err != nil {
		t.Fatalf("grant hero-reject-a potion: %v", err)
	}

	svc := trade.NewWithAssets(inv, eco)
	session, err := svc.Open("hero-reject-a", "hero-reject-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := svc.Offer(session.ID, "hero-reject-a", trade.Offer{
		Items: []inventory.ItemStack{{ItemID: "potion", Quantity: 1}},
	}); err != nil {
		t.Fatalf("offer hero-reject-a: %v", err)
	}

	rejected, err := svc.Reject(session.ID, "hero-reject-b")
	if err != nil {
		t.Fatalf("reject trade: %v", err)
	}
	if rejected.Status != trade.StatusRejected || rejected.RejectedByPlayerID != "hero-reject-b" {
		t.Fatalf("expected rejected trade and rejector, got %+v", rejected)
	}
	if inv.Count("hero-reject-a", "potion") != 1 || inv.FrozenCount("hero-reject-a", "potion") != 0 {
		t.Fatalf("expected rejected trade to restore frozen potion")
	}

	if _, err := svc.Confirm(session.ID, "hero-reject-a"); err != trade.ErrTradeAlreadyClosed {
		t.Fatalf("expected confirm after reject to fail with closed error, got %v", err)
	}
}

func TestServiceRejectStoresStructuredReason(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("hero-reason-a", "potion", 1); err != nil {
		t.Fatalf("grant hero-reason-a potion: %v", err)
	}

	svc := trade.NewWithAssets(inv, eco)
	session, err := svc.Open("hero-reason-a", "hero-reason-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := svc.Offer(session.ID, "hero-reason-a", trade.Offer{
		Items: []inventory.ItemStack{{ItemID: "potion", Quantity: 1}},
	}); err != nil {
		t.Fatalf("offer hero-reason-a: %v", err)
	}

	rejected, err := svc.RejectWithReason(session.ID, "hero-reason-b", trade.RejectionReason{
		Code:    "inventory_full",
		Message: "target inventory full",
	})
	if err != nil {
		t.Fatalf("reject with reason: %v", err)
	}
	if rejected.Rejection == nil {
		t.Fatalf("expected structured rejection metadata")
	}
	if rejected.Rejection.Code != "inventory_full" || rejected.Rejection.Message != "target inventory full" {
		t.Fatalf("expected structured rejection reason, got %+v", rejected.Rejection)
	}
	if rejected.Rejection.ByPlayerID != "hero-reason-b" {
		t.Fatalf("expected rejector tracked in structured reason, got %+v", rejected.Rejection)
	}
}

func TestServiceCloseExpiredReturnsAssetSnapshot(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("hero-snap-a", "potion", 2); err != nil {
		t.Fatalf("grant hero-snap-a potion: %v", err)
	}
	if err := eco.GrantCurrency("hero-snap-a", "gold", 10); err != nil {
		t.Fatalf("grant hero-snap-a gold: %v", err)
	}

	svc := trade.NewWithAssets(inv, eco)
	svc.SetSessionTTL(time.Second)
	session, err := svc.Open("hero-snap-a", "hero-snap-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := svc.Offer(session.ID, "hero-snap-a", trade.Offer{
		Items:      []inventory.ItemStack{{ItemID: "potion", Quantity: 2}},
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 5}},
	}); err != nil {
		t.Fatalf("offer hero-snap-a: %v", err)
	}

	expired, err := svc.CloseExpired(time.Now().Add(2 * time.Second))
	if err != nil {
		t.Fatalf("close expired trades: %v", err)
	}
	if len(expired) != 1 {
		t.Fatalf("expected 1 expired trade, got %d", len(expired))
	}
	if expired[0].Closure == nil {
		t.Fatalf("expected closure snapshot on expired trade")
	}
	if expired[0].Closure.Reason != trade.CloseReasonExpired {
		t.Fatalf("expected expired close reason, got %+v", expired[0].Closure)
	}
	if len(expired[0].Closure.LeftFrozen.Items) != 1 || expired[0].Closure.LeftFrozen.Items[0].Quantity != 2 {
		t.Fatalf("expected left item snapshot before release, got %+v", expired[0].Closure.LeftFrozen)
	}
	if len(expired[0].Closure.LeftFrozen.Currencies) != 1 || expired[0].Closure.LeftFrozen.Currencies[0].Amount != 5 {
		t.Fatalf("expected left currency snapshot before release, got %+v", expired[0].Closure.LeftFrozen)
	}
}

func TestServiceRejectUsesDefaultStructuredReason(t *testing.T) {
	svc := trade.New()
	session, err := svc.Open("hero-default-a", "hero-default-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}

	rejected, err := svc.Reject(session.ID, "hero-default-a")
	if err != nil {
		t.Fatalf("reject trade: %v", err)
	}
	if rejected.Rejection == nil {
		t.Fatalf("expected default structured rejection metadata")
	}
	if rejected.Rejection.ByPlayerID != "hero-default-a" {
		t.Fatalf("expected rejector tracked in default rejection, got %+v", rejected.Rejection)
	}
	if rejected.Rejection.Code == "" {
		t.Fatalf("expected default rejection code, got %+v", rejected.Rejection)
	}
}

func TestServiceRejectWithoutReasonStillBlocksConfirm(t *testing.T) {
	svc := trade.New()
	session, err := svc.Open("hero-block-a", "hero-block-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := svc.Reject(session.ID, "hero-block-b"); err != nil {
		t.Fatalf("reject trade: %v", err)
	}
	if _, err := svc.Confirm(session.ID, "hero-block-a"); !errors.Is(err, trade.ErrTradeAlreadyClosed) {
		t.Fatalf("expected closed error after rejection, got %v", err)
	}
}

func TestServiceConfirmStoresCompletionClosureSnapshot(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("hero-complete-a", "potion", 2); err != nil {
		t.Fatalf("grant hero-complete-a potion: %v", err)
	}
	if err := eco.GrantCurrency("hero-complete-a", "gold", 10); err != nil {
		t.Fatalf("grant hero-complete-a gold: %v", err)
	}
	if err := inv.Grant("hero-complete-b", "elixir", 1); err != nil {
		t.Fatalf("grant hero-complete-b elixir: %v", err)
	}

	svc := trade.NewWithAssets(inv, eco)
	session, err := svc.Open("hero-complete-a", "hero-complete-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := svc.Offer(session.ID, "hero-complete-a", trade.Offer{
		Items:      []inventory.ItemStack{{ItemID: "potion", Quantity: 2}},
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 10}},
	}); err != nil {
		t.Fatalf("offer hero-complete-a: %v", err)
	}
	if _, err := svc.Offer(session.ID, "hero-complete-b", trade.Offer{
		Items: []inventory.ItemStack{{ItemID: "elixir", Quantity: 1}},
	}); err != nil {
		t.Fatalf("offer hero-complete-b: %v", err)
	}
	if _, err := svc.Confirm(session.ID, "hero-complete-a"); err != nil {
		t.Fatalf("confirm hero-complete-a: %v", err)
	}

	completed, err := svc.Confirm(session.ID, "hero-complete-b")
	if err != nil {
		t.Fatalf("confirm hero-complete-b: %v", err)
	}
	if completed.Closure == nil {
		t.Fatalf("expected completion closure snapshot")
	}
	if completed.Closure.Reason != trade.CloseReasonCompleted {
		t.Fatalf("expected completed close reason, got %+v", completed.Closure)
	}
	if len(completed.Closure.LeftFrozen.Items) != 1 || completed.Closure.LeftFrozen.Items[0].Quantity != 2 {
		t.Fatalf("expected left frozen snapshot before completion, got %+v", completed.Closure.LeftFrozen)
	}
	if len(completed.Closure.LeftFrozen.Currencies) != 1 || completed.Closure.LeftFrozen.Currencies[0].Amount != 10 {
		t.Fatalf("expected left frozen currencies before completion, got %+v", completed.Closure.LeftFrozen)
	}
}

func TestServiceArchiveReturnsUnifiedClosedSessionView(t *testing.T) {
	svc := trade.New()
	session, err := svc.Open("hero-archive-a", "hero-archive-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}

	rejected, err := svc.RejectWithReason(session.ID, "hero-archive-b", trade.RejectionReason{
		Code:    "manual_cancel",
		Message: "manual cancel for archive test",
	})
	if err != nil {
		t.Fatalf("reject with reason: %v", err)
	}
	archive, err := svc.Archive(rejected.ID)
	if err != nil {
		t.Fatalf("archive trade: %v", err)
	}
	if archive.SessionID != rejected.ID || archive.Status != trade.StatusRejected {
		t.Fatalf("expected archive basic fields, got %+v", archive)
	}
	if archive.Rejection == nil || archive.Rejection.Code != "manual_cancel" {
		t.Fatalf("expected archive carry structured rejection, got %+v", archive)
	}
	if archive.Closure == nil || archive.Closure.Reason != trade.CloseReasonRejected {
		t.Fatalf("expected archive carry closure snapshot, got %+v", archive)
	}
	if archive.LeftPlayerID != "hero-archive-a" || archive.RightPlayerID != "hero-archive-b" {
		t.Fatalf("expected archive carry participant ids, got %+v", archive)
	}
}

func TestServiceSetAuditTagsPersistsIntoArchiveViewAndStore(t *testing.T) {
	store := &tradeArchiveStoreStub{}
	svc := trade.New()
	svc.SetArchiveStore(store)

	session, err := svc.Open("hero-audit-a", "hero-audit-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := svc.Reject(session.ID, "hero-audit-b"); err != nil {
		t.Fatalf("reject trade: %v", err)
	}

	tagged, err := svc.SetAuditTags(session.ID, []string{"manual_review", "", "manual_review", "needs_compensation"})
	if err != nil {
		t.Fatalf("set audit tags: %v", err)
	}
	if len(tagged.AuditTags) != 2 || tagged.AuditTags[0] != "manual_review" || tagged.AuditTags[1] != "needs_compensation" {
		t.Fatalf("expected normalized audit tags on session, got %+v", tagged.AuditTags)
	}

	archive, err := svc.Archive(session.ID)
	if err != nil {
		t.Fatalf("archive tagged trade: %v", err)
	}
	for _, tag := range []string{"manual_review", "needs_compensation", "rejection_code:rejected_by_player"} {
		found := false
		for _, candidate := range archive.AuditTags {
			if candidate == tag {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected audit tags to flow into archive view with auto strategy tag %q, got %+v", tag, archive.AuditTags)
		}
	}
	if len(store.saved) == 0 {
		t.Fatalf("expected archive store writes after tagging closed session")
	}
	last := store.saved[len(store.saved)-1]
	for _, tag := range []string{"manual_review", "needs_compensation", "rejection_code:rejected_by_player"} {
		found := false
		for _, candidate := range last.AuditTags {
			if candidate == tag {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected archive store refresh to carry audit tag %q, got %+v", tag, last.AuditTags)
		}
	}
}

func TestServiceArchiveAppliesDefaultAuditTagStrategy(t *testing.T) {
	store := &tradeArchiveStoreStub{}
	svc := trade.New()
	svc.SetArchiveStore(store)

	session, err := svc.Open("hero-auto-a", "hero-auto-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := svc.RejectWithReason(session.ID, "hero-auto-b", trade.RejectionReason{
		Code: "inventory_full",
	}); err != nil {
		t.Fatalf("reject with reason: %v", err)
	}

	archive, err := svc.Archive(session.ID)
	if err != nil {
		t.Fatalf("archive rejected trade: %v", err)
	}
	for _, tag := range []string{"manual_review", "rejection_code:inventory_full"} {
		found := false
		for _, candidate := range archive.AuditTags {
			if candidate == tag {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected archive to include auto tag %q, got %+v", tag, archive.AuditTags)
		}
	}
	last := store.saved[len(store.saved)-1]
	if len(last.AuditTags) < 2 {
		t.Fatalf("expected persisted archive to include auto audit tags, got %+v", last.AuditTags)
	}
}

func TestServiceSetAuditTagStrategyOverridesDefaultTradeRules(t *testing.T) {
	store := &tradeArchiveStoreStub{}
	svc := trade.New()
	svc.SetArchiveStore(store)
	svc.SetAuditTagStrategy(tradeAuditTagStrategyStub{tags: []string{"custom_trade_tag"}})

	session, err := svc.Open("hero-custom-a", "hero-custom-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := svc.RejectWithReason(session.ID, "hero-custom-b", trade.RejectionReason{
		Code: "inventory_full",
	}); err != nil {
		t.Fatalf("reject with reason: %v", err)
	}

	archive, err := svc.Archive(session.ID)
	if err != nil {
		t.Fatalf("archive custom-tagged trade: %v", err)
	}
	if len(archive.AuditTags) != 1 || archive.AuditTags[0] != "custom_trade_tag" {
		t.Fatalf("expected custom trade audit tag strategy to replace default tags, got %+v", archive.AuditTags)
	}
}

func TestServiceRepeatConfirmReturnsStableSettlement(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("hero-a", "potion", 1); err != nil {
		t.Fatalf("grant hero-a potion: %v", err)
	}
	if err := inv.Grant("hero-b", "elixir", 1); err != nil {
		t.Fatalf("grant hero-b elixir: %v", err)
	}

	svc := trade.NewWithAssets(inv, eco)
	session, err := svc.Open("hero-a", "hero-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := svc.Offer(session.ID, "hero-a", trade.Offer{
		Items: []inventory.ItemStack{{ItemID: "potion", Quantity: 1}},
	}); err != nil {
		t.Fatalf("offer hero-a: %v", err)
	}
	if _, err := svc.Offer(session.ID, "hero-b", trade.Offer{
		Items: []inventory.ItemStack{{ItemID: "elixir", Quantity: 1}},
	}); err != nil {
		t.Fatalf("offer hero-b: %v", err)
	}
	if _, err := svc.Confirm(session.ID, "hero-a"); err != nil {
		t.Fatalf("confirm hero-a: %v", err)
	}

	completed, err := svc.Confirm(session.ID, "hero-b")
	if err != nil {
		t.Fatalf("confirm hero-b: %v", err)
	}
	if completed.Settlement == nil {
		t.Fatalf("expected settlement after completion")
	}
	completedAt := completed.Settlement.CompletedAt

	repeated, err := svc.Confirm(session.ID, "hero-a")
	if err != nil {
		t.Fatalf("repeat confirm: %v", err)
	}
	if repeated.Settlement == nil {
		t.Fatalf("expected settlement on repeated confirm")
	}
	if !repeated.Settlement.CompletedAt.Equal(completedAt) {
		t.Fatalf("expected repeated confirm to return same settlement timestamp")
	}
	if inv.Count("hero-a", "elixir") != 1 || inv.Count("hero-b", "potion") != 1 {
		t.Fatalf("expected repeated confirm not to settle assets twice")
	}
}

func TestServiceConfirmPersistsArchiveWhenSettlementCompletes(t *testing.T) {
	inv := inventory.New()
	eco := economy.New(inv)
	if err := inv.Grant("hero-persist-a", "potion", 1); err != nil {
		t.Fatalf("grant hero-persist-a potion: %v", err)
	}
	if err := inv.Grant("hero-persist-b", "elixir", 1); err != nil {
		t.Fatalf("grant hero-persist-b elixir: %v", err)
	}

	svc := trade.NewWithAssets(inv, eco)
	store := &tradeArchiveStoreStub{}
	setter, ok := any(svc).(interface {
		SetArchiveStore(trade.ArchiveStore)
	})
	if !ok {
		t.Fatalf("expected trade service to expose archive store setter")
	}
	setter.SetArchiveStore(store)

	session, err := svc.Open("hero-persist-a", "hero-persist-b")
	if err != nil {
		t.Fatalf("open trade: %v", err)
	}
	if _, err := svc.Offer(session.ID, "hero-persist-a", trade.Offer{
		Items: []inventory.ItemStack{{ItemID: "potion", Quantity: 1}},
	}); err != nil {
		t.Fatalf("offer hero-persist-a: %v", err)
	}
	if _, err := svc.Offer(session.ID, "hero-persist-b", trade.Offer{
		Items: []inventory.ItemStack{{ItemID: "elixir", Quantity: 1}},
	}); err != nil {
		t.Fatalf("offer hero-persist-b: %v", err)
	}
	if _, err := svc.Confirm(session.ID, "hero-persist-a"); err != nil {
		t.Fatalf("confirm hero-persist-a: %v", err)
	}
	completed, err := svc.Confirm(session.ID, "hero-persist-b")
	if err != nil {
		t.Fatalf("confirm hero-persist-b: %v", err)
	}
	if completed.Status != trade.StatusCompleted {
		t.Fatalf("expected completed trade, got %+v", completed)
	}
	if len(store.saved) != 1 {
		t.Fatalf("expected one persisted trade archive, got %d", len(store.saved))
	}
	if store.saved[0].SessionID != completed.ID || store.saved[0].Status != trade.StatusCompleted {
		t.Fatalf("expected persisted completed archive, got %+v", store.saved[0])
	}
	if store.saved[0].Settlement == nil || store.saved[0].Closure == nil {
		t.Fatalf("expected persisted archive to carry settlement and closure, got %+v", store.saved[0])
	}
	if store.saved[0].LeftPlayerID != "hero-persist-a" || store.saved[0].RightPlayerID != "hero-persist-b" {
		t.Fatalf("expected persisted archive to carry participant ids, got %+v", store.saved[0])
	}
}
