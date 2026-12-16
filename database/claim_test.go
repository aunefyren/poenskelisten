package database

import (
	"errors"
	"testing"

	"aunefyren/poenskelisten/models"

	"github.com/google/uuid"
)

func stringPtr(s string) *string { return &s }

func floatPtr(f float64) *float64 { return &f }

// liveClaimOf returns the ID of the user's live claim of a wish.
func liveClaimOf(t *testing.T, wishID, userID uuid.UUID) uuid.UUID {
	t.Helper()
	claim, err := claimOfUser(Instance, wishID, userID)
	if err != nil || claim == nil {
		t.Fatalf("claimOfUser = (%v, %v), want a claim", claim, err)
	}
	return claim.ID
}

// sharedClaimSetup is a wish claimed by organizer, with partner on the claim
// too.
func sharedClaimSetup(t *testing.T) (wish models.Wish, organizer, partner models.User, claimID uuid.UUID) {
	t.Helper()
	owner := createTestUser(t)
	organizer = createTestUser(t)
	partner = createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish = createWishForOwner(t, wishlist.ID, owner.ID, "Lego set")
	if err := claimWish(wish.ID, organizer.ID, 1); err != nil {
		t.Fatalf("failed to claim: %v", err)
	}
	claimID = liveClaimOf(t, wish.ID, organizer.ID)
	open := true
	if err := UpdateWishClaim(wish.ID, organizer.ID, nil, &open); err != nil {
		t.Fatalf("failed to open the claim: %v", err)
	}
	if err := JoinWishClaim(wish.ID, claimID, partner.ID, nil); err != nil {
		t.Fatalf("failed to join the claim: %v", err)
	}
	return
}

func TestWishClaimPlanStartsPlanned(t *testing.T) {
	setupTestDB(t)
	_, organizer, partner, claimID := sharedClaimSetup(t)

	plan, err := GetWishClaimPlan(claimID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if plan.Progress != models.WishClaimPlanned || plan.Note != "" {
		t.Errorf("plan = %+v, want planned with no note", plan)
	}
	if len(plan.Contributions) != 2 || plan.Contributions[organizer.ID] != nil || plan.Contributions[partner.ID] != nil {
		t.Errorf("contributions = %v, want both people with nothing set", plan.Contributions)
	}
}

func TestGetWishClaimPlanUnknownClaim(t *testing.T) {
	setupTestDB(t)
	if _, err := GetWishClaimPlan(uuid.New()); !errors.Is(err, ErrJoinedClaimNotFound) {
		t.Errorf("err = %v, want ErrJoinedClaimNotFound", err)
	}
}

func TestUpdateWishClaimPlan(t *testing.T) {
	setupTestDB(t)
	wish, organizer, partner, claimID := sharedClaimSetup(t)

	// Anyone on the claim changes its progress and note, and their own amount.
	if err := UpdateWishClaimPlan(wish.ID, partner.ID, WishClaimPlanChange{
		Progress:     stringPtr(models.WishClaimBought),
		Note:         stringPtr("Ordered online"),
		Contribution: floatPtr(250),
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := UpdateWishClaimPlan(wish.ID, organizer.ID, WishClaimPlanChange{Contribution: floatPtr(300)}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	plan, err := GetWishClaimPlan(claimID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if plan.Progress != models.WishClaimBought || plan.Note != "Ordered online" {
		t.Errorf("plan = %+v, want bought with the note", plan)
	}
	if got := plan.Contributions[partner.ID]; got == nil || *got != 250 {
		t.Errorf("partner's amount = %v, want 250", got)
	}
	if got := plan.Contributions[organizer.ID]; got == nil || *got != 300 {
		t.Errorf("organizer's amount = %v, want 300", got)
	}

	// Leaving out a field keeps it; clearing an amount removes only that one.
	if err := UpdateWishClaimPlan(wish.ID, partner.ID, WishClaimPlanChange{ClearContribution: true}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	plan, err = GetWishClaimPlan(claimID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if plan.Progress != models.WishClaimBought || plan.Note != "Ordered online" {
		t.Errorf("plan = %+v, want it unchanged", plan)
	}
	if plan.Contributions[partner.ID] != nil {
		t.Errorf("partner's amount = %v, want it cleared", *plan.Contributions[partner.ID])
	}
	if got := plan.Contributions[organizer.ID]; got == nil || *got != 300 {
		t.Errorf("organizer's amount = %v, want it kept", got)
	}
}

func TestUpdateWishClaimPlanRefusesSomeoneNotOnTheClaim(t *testing.T) {
	setupTestDB(t)
	wish, _, _, _ := sharedClaimSetup(t)
	stranger := createTestUser(t)

	err := UpdateWishClaimPlan(wish.ID, stranger.ID, WishClaimPlanChange{Progress: stringPtr(models.WishClaimGiven)})
	if !errors.Is(err, ErrWishClaimNotFound) {
		t.Errorf("err = %v, want ErrWishClaimNotFound", err)
	}
	if err := UpdateWishClaimPlan(uuid.New(), stranger.ID, WishClaimPlanChange{Progress: stringPtr(models.WishClaimGiven)}); !errors.Is(err, ErrWishClaimNotFound) {
		t.Errorf("unknown wish: err = %v, want ErrWishClaimNotFound", err)
	}
}

// The plan belongs to the claim: it stays when the organizer leaves and
// someone else takes over, and stays as history once the claim is released.
// Leaving takes the person's amount with them.
func TestWishClaimPlanOutlivesItsPeople(t *testing.T) {
	setupTestDB(t)
	wish, organizer, partner, claimID := sharedClaimSetup(t)
	if err := UpdateWishClaimPlan(wish.ID, organizer.ID, WishClaimPlanChange{Note: stringPtr("Split it"), Contribution: floatPtr(100)}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if err := LeaveWishClaim(wish.ID, organizer.ID); err != nil {
		t.Fatalf("failed to leave: %v", err)
	}
	plan, err := GetWishClaimPlan(claimID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if plan.Note != "Split it" {
		t.Errorf("note = %q after the organizer left, want it kept", plan.Note)
	}
	if _, onIt := plan.Contributions[organizer.ID]; onIt || len(plan.Contributions) != 1 {
		t.Errorf("contributions = %v, want only the partner's", plan.Contributions)
	}

	if err := LeaveWishClaim(wish.ID, partner.ID); err != nil {
		t.Fatalf("failed to leave: %v", err)
	}
	if plan, err := GetWishClaimPlan(claimID); err != nil || plan.Note != "Split it" {
		t.Errorf("released claim's plan = (%+v, %v), want the note kept", plan, err)
	}
	if err := UpdateWishClaimPlan(wish.ID, partner.ID, WishClaimPlanChange{Note: stringPtr("x")}); !errors.Is(err, ErrWishClaimNotFound) {
		t.Errorf("err = %v, want ErrWishClaimNotFound on a released claim", err)
	}
}

func TestGetLiveClaimWishIDsOfUser(t *testing.T) {
	setupTestDB(t)
	wish, organizer, partner, _ := sharedClaimSetup(t)

	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	other := createWishForOwner(t, wishlist.ID, owner.ID, "Scarf")
	if err := claimWish(other.ID, organizer.ID, 1); err != nil {
		t.Fatalf("failed to claim: %v", err)
	}

	got, err := GetLiveClaimWishIDsOfUser(organizer.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 || got[0] != wish.ID || got[1] != other.ID {
		t.Errorf("organizer's wishes = %v, want [%v %v]", got, wish.ID, other.ID)
	}
	if got, err := GetLiveClaimWishIDsOfUser(partner.ID); err != nil || len(got) != 1 || got[0] != wish.ID {
		t.Errorf("partner's wishes = (%v, %v), want the shared one", got, err)
	}

	// A released claim, and a claim of a deleted wish, aren't listed.
	if err := LeaveWishClaim(other.ID, organizer.ID); err != nil {
		t.Fatalf("failed to leave: %v", err)
	}
	if err := Instance.Delete(&models.Wish{}, "wishes.id = ?", wish.ID).Error; err != nil {
		t.Fatalf("failed to delete the wish: %v", err)
	}
	if got, err := GetLiveClaimWishIDsOfUser(organizer.ID); err != nil || len(got) != 0 {
		t.Errorf("organizer's wishes = (%v, %v), want none", got, err)
	}
}

// Taking over a wish moves some people's share of a claim onto a copy of it.
// The copy keeps the claim's plan and the list it was made through, and each
// person moved keeps what they pay.
func TestSplitWishOffWishlistKeepsThePlan(t *testing.T) {
	setupTestDB(t)
	wish, list, _, _, _, stayed := splitFixture(t)
	organizer := claimOrganizer(t, stayed)
	joiner := createTestUser(t).ID
	joinTestClaim(t, wish.ID, stayed, joiner)
	if err := Instance.Model(&models.WishClaim{}).Where("id = ?", stayed).Update("wishlist_id", list.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := UpdateWishClaimPlan(wish.ID, joiner, WishClaimPlanChange{Progress: stringPtr(models.WishClaimBought), Note: stringPtr("Wrapped"), Contribution: floatPtr(40)}); err != nil {
		t.Fatalf("UpdateWishClaimPlan: %v", err)
	}

	split := models.Wish{Name: "Copy", Enabled: true, OwnerID: list.OwnerID, Quantity: 2}
	split.ID = uuid.New()
	split, err := SplitWishOffWishlist(wish.ID, wish.OwnerID, list.ID, split, nil, []ClaimShare{{ClaimID: stayed, UserIDs: []uuid.UUID{joiner}}})
	if err != nil {
		t.Fatalf("SplitWishOffWishlist: %v", err)
	}

	moved, err := GetLiveClaimOfUser(split.ID, joiner)
	if err != nil || moved == nil {
		t.Fatalf("the joiner's claim of the copy = (%v, %v), want one", moved, err)
	}
	if moved.WishlistID == nil || *moved.WishlistID != list.ID {
		t.Errorf("copy's claim list = %v, want %v", moved.WishlistID, list.ID)
	}
	plan, err := GetWishClaimPlan(moved.ID)
	if err != nil {
		t.Fatalf("GetWishClaimPlan: %v", err)
	}
	if plan.Progress != models.WishClaimBought || plan.Note != "Wrapped" {
		t.Errorf("copy's plan = %+v, want bought with the note", plan)
	}
	if amount := plan.Contributions[joiner]; amount == nil || *amount != 40 {
		t.Errorf("joiner's amount on the copy = %v, want 40", amount)
	}
	if claim, err := GetLiveClaimOfUser(wish.ID, organizer); err != nil || claim == nil || claim.ID != stayed {
		t.Errorf("organizer's claim = (%v, %v), want the original", claim, err)
	}
}

func TestGetLiveClaimOfUser(t *testing.T) {
	setupTestDB(t)
	wish, organizer, partner, claimID := sharedClaimSetup(t)
	for _, userID := range []uuid.UUID{organizer.ID, partner.ID} {
		if claim, err := GetLiveClaimOfUser(wish.ID, userID); err != nil || claim == nil || claim.ID != claimID {
			t.Errorf("GetLiveClaimOfUser = (%v, %v), want %v", claim, err, claimID)
		}
	}
	if claim, err := GetLiveClaimOfUser(wish.ID, createTestUser(t).ID); err != nil || claim != nil {
		t.Errorf("stranger's claim = (%v, %v), want none", claim, err)
	}
}

// "Your claim" saves a claim's settings and its plan in one change: only
// its organizer may change the settings, and a change that can't be made
// saves nothing.
func TestUpdateWishClaimPlanClaimSettings(t *testing.T) {
	setupTestDB(t)
	wish, organizer, partner, claimID := sharedClaimSetup(t)
	setWishQuantity(t, wish.ID, 3)

	closed := false
	if err := UpdateWishClaimPlan(wish.ID, organizer.ID, WishClaimPlanChange{Quantity: intPtr(2), OpenToJoin: &closed, Note: stringPtr("Two sets")}); err != nil {
		t.Fatalf("UpdateWishClaimPlan: %v", err)
	}
	var claim models.WishClaim
	if err := Instance.Where("id = ?", claimID).First(&claim).Error; err != nil {
		t.Fatal(err)
	}
	if claim.Quantity != 2 || claim.OpenToJoin || claim.Note != "Two sets" {
		t.Errorf("claim = %d units, open %v, note %q; want 2, closed, the note", claim.Quantity, claim.OpenToJoin, claim.Note)
	}

	if err := UpdateWishClaimPlan(wish.ID, partner.ID, WishClaimPlanChange{OpenToJoin: &closed, Note: stringPtr("Joiner")}); !errors.Is(err, ErrNotWishClaimOrganizer) {
		t.Errorf("joiner changing the settings = %v, want ErrNotWishClaimOrganizer", err)
	}
	err := UpdateWishClaimPlan(wish.ID, organizer.ID, WishClaimPlanChange{Quantity: intPtr(4), Note: stringPtr("Too many")})
	var unavailable *UnitsUnavailableError
	if !errors.As(err, &unavailable) || unavailable.Available != 3 {
		t.Errorf("asking for 4 of 3 = %v, want a UnitsUnavailableError with 3 available", err)
	}
	if plan, err := GetWishClaimPlan(claimID); err != nil || plan.Note != "Two sets" {
		t.Errorf("note after the refused changes = %q (%v), want it unchanged", plan.Note, err)
	}
}

// Claiming and joining can set what the caller pays, and claiming can start
// the note and open the claim to others.
func TestClaimAndJoinStartThePlan(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	organizer := createTestUser(t)
	partner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Bike")

	claim := models.WishClaim{WishID: wish.ID, UserID: organizer.ID, Quantity: 1, OpenToJoin: true, Note: "Red one"}
	claim.ID = uuid.New()
	if _, err := CreateWishClaimInDB(claim, floatPtr(300)); err != nil {
		t.Fatalf("CreateWishClaimInDB: %v", err)
	}
	if err := JoinWishClaim(wish.ID, claim.ID, partner.ID, floatPtr(200)); err != nil {
		t.Fatalf("JoinWishClaim: %v", err)
	}

	plan, err := GetWishClaimPlan(claim.ID)
	if err != nil {
		t.Fatalf("GetWishClaimPlan: %v", err)
	}
	if plan.Note != "Red one" || plan.Progress != models.WishClaimPlanned {
		t.Errorf("plan = %+v, want planned with the note", plan)
	}
	for userID, want := range map[uuid.UUID]float64{organizer.ID: 300, partner.ID: 200} {
		if amount := plan.Contributions[userID]; amount == nil || *amount != want {
			t.Errorf("amount of %v = %v, want %v", userID, amount, want)
		}
	}
}
