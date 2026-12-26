package database

import (
	"errors"
	"sync"
	"testing"

	"aunefyren/poenskelisten/models"

	"github.com/google/uuid"
)

// claimState reads a claim whatever its state.
func claimState(t *testing.T, claimID uuid.UUID) models.WishClaim {
	t.Helper()
	var claim models.WishClaim
	if err := Instance.Where("wish_claims.id = ?", claimID).First(&claim).Error; err != nil {
		t.Fatalf("failed to read claim: %v", err)
	}
	return claim
}

func TestCountsAsGiven(t *testing.T) {
	cases := []struct {
		progress, state, reason string
		want                    bool
	}{
		{models.WishClaimGiven, models.WishClaimArchived, models.WishClaimWishReceived, true},
		{models.WishClaimBought, models.WishClaimArchived, models.WishClaimWishReceived, true},
		{models.WishClaimPlanned, models.WishClaimArchived, models.WishClaimWishReceived, false},
		{models.WishClaimGiven, models.WishClaimArchived, models.WishClaimWishWantedAgain, true},
		{models.WishClaimBought, models.WishClaimArchived, models.WishClaimWishWantedAgain, false},
		{models.WishClaimPlanned, models.WishClaimArchived, models.WishClaimWishWantedAgain, false},
		{models.WishClaimGiven, models.WishClaimActive, "", true},
		{models.WishClaimBought, models.WishClaimActive, "", false},
	}
	for _, c := range cases {
		claim := models.WishClaim{Progress: c.progress, State: c.state, ArchiveReason: c.reason}
		if got := claim.CountsAsGiven(); got != c.want {
			t.Errorf("CountsAsGiven(%s, %s, %q) = %v, want %v", c.progress, c.state, c.reason, got, c.want)
		}
	}
}

func TestArchiveWishesReceived(t *testing.T) {
	setupTestDB(t)
	wish, organizer, partner, claimID := sharedClaimSetup(t)
	price := 250.0
	wish.Price = &price
	if _, err := UpdateWishInDB(wish); err != nil {
		t.Fatal(err)
	}

	buyers, err := ArchiveWishes([]uuid.UUID{wish.ID}, nil)
	if err != nil || len(buyers) != 0 {
		t.Fatalf("ArchiveWishes = (%v, %v), want nobody to tell about a received wish", buyers, err)
	}
	if found, err := GetWishByWishID(wish.ID); err != nil || found != nil {
		t.Errorf("GetWishByWishID = (%v, %v), want the wish off every list", found, err)
	}
	received, err := GetReceivedWishes(wish.OwnerID)
	if err != nil || len(received) != 1 || received[0].ID != wish.ID || received[0].ReceivedAt == nil {
		t.Errorf("GetReceivedWishes = (%+v, %v), want the wish", received, err)
	}
	if others, err := GetReceivedWishes(organizer.ID); err != nil || len(others) != 0 {
		t.Errorf("GetReceivedWishes of the buyer = (%v, %v), want none", others, err)
	}

	claim := claimState(t, claimID)
	if claim.State != models.WishClaimArchived || claim.Enabled || claim.ArchiveReason != models.WishClaimWishReceived ||
		claim.ArchivedAt == nil || claim.WishName != wish.Name || claim.WishPrice == nil || *claim.WishPrice != price || claim.Progress != models.WishClaimPlanned {
		t.Errorf("claim = %+v, want archived as received with the wish's name and price, its progress untouched", claim)
	}
	for _, user := range []models.User{organizer, partner} {
		if claims, err := GetArchivedClaimsOfUser(user.ID); err != nil || len(claims) != 1 || claims[0].ID != claimID {
			t.Errorf("GetArchivedClaimsOfUser = (%v, %v), want the claim", claims, err)
		}
	}
	if err := claimWish(wish.ID, createTestUser(t).ID, 1); !errors.Is(err, ErrClaimedWishNotFound) {
		t.Errorf("claiming a received wish = %v, want ErrClaimedWishNotFound", err)
	}
	// An edit that read the wish before it was received saves its old copy.
	if _, err := UpdateWishInDB(wish); err != nil {
		t.Fatal(err)
	}
	if found, _ := GetWishByWishID(wish.ID); found != nil {
		t.Error("saving a stale copy put the received wish back on its list")
	}
}

func TestArchiveWishesWantedAgain(t *testing.T) {
	setupTestDB(t)
	wish, organizer, partner, claimID := sharedClaimSetup(t)
	unclaimed := createWishForOwner(t, wish.WishlistID, wish.OwnerID, "Wool socks")

	buyers, err := ArchiveWishes(nil, []uuid.UUID{wish.ID, unclaimed.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got := buyers[wish.ID]; len(got) != 2 || got[0] != organizer.ID || got[1] != partner.ID || len(buyers[unclaimed.ID]) != 0 {
		t.Errorf("buyers = %v, want both people on the claim and nobody for the other wish", buyers)
	}
	if claim := claimState(t, claimID); claim.State != models.WishClaimArchived || claim.ArchiveReason != models.WishClaimWishWantedAgain {
		t.Errorf("claim = %+v, want archived as wanted again", claim)
	}
	if err := claimWish(wish.ID, partner.ID, 1); err != nil {
		t.Errorf("claiming the wish again = %v, want it free", err)
	}
}

func TestArchiveWishesSavesAllOrNothing(t *testing.T) {
	setupTestDB(t)
	wish, organizer, _, _ := sharedClaimSetup(t)
	if _, err := ArchiveWishes([]uuid.UUID{wish.ID, uuid.New()}, nil); !errors.Is(err, ErrWishNotFound) {
		t.Errorf("error = %v, want ErrWishNotFound", err)
	}
	if found, _ := GetWishByWishID(wish.ID); found == nil || !isOnClaim(t, wish.ID, organizer.ID) {
		t.Error("a refused call changed the wish or its claim")
	}
	if _, err := ArchiveWishes([]uuid.UUID{wish.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ArchiveWishes(nil, []uuid.UUID{wish.ID}); !errors.Is(err, ErrWishNotFound) {
		t.Errorf("ending the claims of a received wish = %v, want ErrWishNotFound", err)
	}
}

func TestPutBackWishRestoresTheClaims(t *testing.T) {
	setupTestDB(t)
	wish, organizer, partner, claimID := sharedClaimSetup(t)
	// An earlier claim, archived before the wish was last received, stays so.
	if _, err := ArchiveWishes(nil, []uuid.UUID{wish.ID}); err != nil {
		t.Fatal(err)
	}
	if err := claimWish(wish.ID, organizer.ID, 1); err != nil {
		t.Fatal(err)
	}
	second := liveClaimOf(t, wish.ID, organizer.ID)
	if err := UpdateWishClaimPlan(wish.ID, organizer.ID, WishClaimPlanChange{Progress: stringPtr(models.WishClaimBought), Contribution: floatPtr(80)}); err != nil {
		t.Fatal(err)
	}
	if _, err := ArchiveWishes([]uuid.UUID{wish.ID}, nil); err != nil {
		t.Fatal(err)
	}

	if err := PutBackWish(wish.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	if found, _ := GetWishByWishID(wish.ID); found == nil || found.ReceivedAt != nil {
		t.Errorf("wish = %+v, want it back", found)
	}
	if got := liveClaimOf(t, wish.ID, organizer.ID); got != second {
		t.Errorf("live claim = %v, want %v", got, second)
	}
	plan, err := GetWishClaimPlan(second)
	if err != nil || plan.Progress != models.WishClaimBought || plan.Contributions[organizer.ID] == nil || *plan.Contributions[organizer.ID] != 80 {
		t.Errorf("plan = (%+v, %v), want it as it was", plan, err)
	}
	if claim := claimState(t, claimID); claim.State != models.WishClaimArchived {
		t.Errorf("the earlier claim is %s, want it still archived", claim.State)
	}
	if isOnClaim(t, wish.ID, partner.ID) {
		t.Error("the partner is on a live claim again through the earlier one")
	}
	if err := PutBackWish(wish.ID, true, nil); !errors.Is(err, ErrReceivedWishNotFound) {
		t.Errorf("putting it back twice = %v, want ErrReceivedWishNotFound", err)
	}
}

func TestPutBackWishWithoutTheClaims(t *testing.T) {
	setupTestDB(t)
	wish, organizer, _, claimID := sharedClaimSetup(t)
	if _, err := ArchiveWishes([]uuid.UUID{wish.ID}, nil); err != nil {
		t.Fatal(err)
	}
	other := createTestWishlist(t, wish.OwnerID)
	if err := PutBackWish(wish.ID, false, &other.ID); err != nil {
		t.Fatal(err)
	}
	if claim := claimState(t, claimID); claim.State != models.WishClaimArchived {
		t.Errorf("claim = %s, want it kept as history", claim.State)
	}
	if err := claimWish(wish.ID, organizer.ID, 1); err != nil {
		t.Errorf("claiming the wish again = %v", err)
	}
	if _, wishes, err := GetWishesFromWishlist(other.ID); err != nil || len(wishes) != 1 {
		t.Errorf("wishes on the other list = (%v, %v), want the wish", wishes, err)
	}
}

// Whoever has taken a gift off their page isn't put back on its claim.
func TestLeaveArchivedClaim(t *testing.T) {
	setupTestDB(t)
	wish, organizer, partner, claimID := sharedClaimSetup(t)
	outsider := createTestUser(t)
	if err := LeaveArchivedClaim(claimID, organizer.ID); !errors.Is(err, ErrArchivedClaimNotFound) {
		t.Errorf("leaving a live claim = %v, want ErrArchivedClaimNotFound", err)
	}
	if _, err := ArchiveWishes([]uuid.UUID{wish.ID}, nil); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(uuid.UUID, uuid.UUID) error{"confirm": ConfirmClaimGiven, "leave": LeaveArchivedClaim} {
		if err := change(claimID, outsider.ID); !errors.Is(err, ErrArchivedClaimNotFound) {
			t.Errorf("%s by someone off the claim = %v, want ErrArchivedClaimNotFound", name, err)
		}
	}
	if err := ConfirmClaimGiven(claimID, partner.ID); err != nil {
		t.Fatal(err)
	}
	if err := LeaveArchivedClaim(claimID, organizer.ID); err != nil {
		t.Fatal(err)
	}
	if claim := claimState(t, claimID); claim.State != models.WishClaimArchived || claim.UserID != partner.ID || claim.Progress != models.WishClaimGiven {
		t.Errorf("claim = %+v, want it given and handed to the partner", claim)
	}
	if err := LeaveArchivedClaim(claimID, partner.ID); err != nil {
		t.Fatal(err)
	}
	if err := PutBackWish(wish.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	if isOnClaim(t, wish.ID, organizer.ID) || isOnClaim(t, wish.ID, partner.ID) {
		t.Error("undoing put someone who had left back on the claim")
	}
}

func TestDeletedUserLeavesTheHistory(t *testing.T) {
	setupTestDB(t)
	wish, organizer, partner, claimID := sharedClaimSetup(t)
	if _, err := ArchiveWishes([]uuid.UUID{wish.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := LeaveWishClaimsOfUser(organizer.ID); err != nil {
		t.Fatal(err)
	}
	objects, err := GetWishClaimObjects([]models.WishClaim{claimState(t, claimID)})
	if err != nil || len(objects[claimID].Participants) != 1 || objects[claimID].Participants[0].ID != partner.ID {
		t.Errorf("people = (%+v, %v), want the partner alone", objects[claimID].Participants, err)
	}
}

func TestReceivedWishesOutliveTheirWishlist(t *testing.T) {
	setupTestDB(t)
	owner, collaborator := createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	received := createWishForOwner(t, wishlist.ID, owner.ID, "Lego set")
	deleted := createWishForOwner(t, wishlist.ID, owner.ID, "Wool socks")
	entry := models.WishlistCollaborator{WishlistID: wishlist.ID, UserID: collaborator.ID, Enabled: true}
	entry.ID = uuid.New()
	if err := CreateWishlistCollaboratorInDB(entry); err != nil {
		t.Fatal(err)
	}
	if _, err := ArchiveWishes([]uuid.UUID{received.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if wishes, err := GetReceivedWishes(collaborator.ID); err != nil || len(wishes) != 1 {
		t.Errorf("received wishes of the collaborator = (%v, %v), want one", wishes, err)
	}

	wishlist.Enabled = false
	if _, err := UpdateWishlistInDB(wishlist); err != nil {
		t.Fatal(err)
	}
	if ids, err := GetWishIDsOnlyOnWishlist(wishlist.ID); err != nil || len(ids) != 1 || ids[0] != deleted.ID {
		t.Errorf("wishes whose images go = (%v, %v), want only the one not received", ids, err)
	}
	if wishes, err := GetReceivedWishes(owner.ID); err != nil || len(wishes) != 1 {
		t.Errorf("received wishes of the owner = (%v, %v), want one", wishes, err)
	}
	if wishes, err := GetReceivedWishes(collaborator.ID); err != nil || len(wishes) != 0 {
		t.Errorf("received wishes of the collaborator = (%v, %v), want none once the list is gone", wishes, err)
	}

	if err := DeleteReceivedWish(received.ID); err != nil {
		t.Fatal(err)
	}
	if err := DeleteReceivedWish(received.ID); !errors.Is(err, ErrReceivedWishNotFound) {
		t.Errorf("deleting it twice = %v, want ErrReceivedWishNotFound", err)
	}
	if wishes, _ := GetReceivedWishes(owner.ID); len(wishes) != 0 {
		t.Errorf("received wishes = %v, want none", wishes)
	}
}

// A claim sent as the wish is marked as received either makes it into the
// archive or is refused: none stays live on a wish that has left its lists.
func TestClaimRacingAReceivedWish(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	for i := 0; i < 10; i++ {
		buyer := createTestUser(t)
		wish := createWishForOwner(t, wishlist.ID, owner.ID, "Wish "+uuid.NewString())
		var wait sync.WaitGroup
		wait.Add(2)
		go func() { defer wait.Done(); _ = claimWish(wish.ID, buyer.ID, 1) }()
		go func() { defer wait.Done(); _, _ = ArchiveWishes([]uuid.UUID{wish.ID}, nil) }()
		wait.Wait()
		if isOnClaim(t, wish.ID, buyer.ID) {
			t.Fatal("a received wish has a live claim")
		}
	}
}

func TestReceivedFailsOnDatabaseErrors(t *testing.T) {
	id := uuid.New()
	runClosedDBCases(t, map[string]func() error{
		"ArchiveWishes":              func() error { _, err := ArchiveWishes([]uuid.UUID{id}, nil); return err },
		"PutBackWish":                func() error { return PutBackWish(id, true, nil) },
		"DeleteReceivedWish":         func() error { return DeleteReceivedWish(id) },
		"GetReceivedWish":            func() error { _, err := GetReceivedWish(id); return err },
		"GetReceivedWishes":          func() error { _, err := GetReceivedWishes(id); return err },
		"GetWishlistsOfReceivedWish": func() error { _, err := GetWishlistsOfReceivedWish(id); return err },
		"GetArchivedClaimsOfUser":    func() error { _, err := GetArchivedClaimsOfUser(id); return err },
		"GetWishClaimObjects":        func() error { _, err := GetWishClaimObjects([]models.WishClaim{{}}); return err },
		"GetOwnerIDOfWish":           func() error { _, err := GetOwnerIDOfWish(id); return err },
		"ConfirmClaimGiven":          func() error { return ConfirmClaimGiven(id, id) },
	})
}
