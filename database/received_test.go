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
		{models.WishClaimBought, models.WishClaimArchived, models.WishClaimWishReceivedEarly, false},
		{models.WishClaimBought, models.WishClaimArchived, models.WishClaimWishRemoved, false},
		{models.WishClaimGiven, models.WishClaimArchived, models.WishClaimWishRemoved, true},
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

	buyers, err := ArchiveWishes(gotAll(wish.ID), nil)
	if err != nil || len(buyers[wish.ID]) != 2 {
		t.Fatalf("ArchiveWishes = (%v, %v), want both buyers", buyers, err)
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
	if _, err := ArchiveWishes(gotAll(wish.ID, uuid.New()), nil); !errors.Is(err, ErrWishNotFound) {
		t.Errorf("error = %v, want ErrWishNotFound", err)
	}
	if found, _ := GetWishByWishID(wish.ID); found == nil || !isOnClaim(t, wish.ID, organizer.ID) {
		t.Error("a refused call changed the wish or its claim")
	}
	if _, err := ArchiveWishes(gotAll(wish.ID), nil); err != nil {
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
	if _, err := ArchiveWishes(gotAll(wish.ID), nil); err != nil {
		t.Fatal(err)
	}

	if _, err := PutBackWish(wish.ID, true, nil); err != nil {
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
	if _, err := PutBackWish(wish.ID, true, nil); !errors.Is(err, ErrReceivedWishNotFound) {
		t.Errorf("putting it back twice = %v, want ErrReceivedWishNotFound", err)
	}
}

func TestPutBackWishWithoutTheClaims(t *testing.T) {
	setupTestDB(t)
	wish, organizer, _, claimID := sharedClaimSetup(t)
	if _, err := ArchiveWishes(gotAll(wish.ID), nil); err != nil {
		t.Fatal(err)
	}
	other := createTestWishlist(t, wish.OwnerID)
	if _, err := PutBackWish(wish.ID, false, &other.ID); err != nil {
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

// Whoever takes a gift off their page leaves it to the others, until undoing
// brings their claim back as it was.
func TestDismissArchivedClaim(t *testing.T) {
	setupTestDB(t)
	wish, organizer, partner, claimID := sharedClaimSetup(t)
	outsider := createTestUser(t)
	if err := DismissArchivedClaim(claimID, organizer.ID); !errors.Is(err, ErrArchivedClaimNotFound) {
		t.Errorf("leaving a live claim = %v, want ErrArchivedClaimNotFound", err)
	}
	if _, err := ArchiveWishes(gotAll(wish.ID), nil); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(uuid.UUID, uuid.UUID) error{"confirm": ConfirmClaimGiven, "dismiss": DismissArchivedClaim} {
		if err := change(claimID, outsider.ID); !errors.Is(err, ErrArchivedClaimNotFound) {
			t.Errorf("%s by someone off the claim = %v, want ErrArchivedClaimNotFound", name, err)
		}
	}
	if err := ConfirmClaimGiven(claimID, partner.ID); err != nil {
		t.Fatal(err)
	}
	if err := DismissArchivedClaim(claimID, organizer.ID); err != nil {
		t.Fatal(err)
	}
	if claim := claimState(t, claimID); claim.State != models.WishClaimArchived || claim.Progress != models.WishClaimGiven {
		t.Errorf("claim = %+v, want it given", claim)
	}
	if claims, err := GetArchivedClaimsOfUser(organizer.ID); err != nil || len(claims) != 0 {
		t.Errorf("claims of who dismissed it = (%v, %v), want none", claims, err)
	}
	objects, err := GetWishClaimObjects([]models.WishClaim{claimState(t, claimID)})
	if people := objects[claimID].Participants; err != nil || len(people) != 1 || people[0].ID != partner.ID {
		t.Errorf("people = (%+v, %v), want the partner alone", people, err)
	}
	if err := DismissArchivedClaim(claimID, partner.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := PutBackWish(wish.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	if !isOnClaim(t, wish.ID, organizer.ID) || !isOnClaim(t, wish.ID, partner.ID) {
		t.Error("undoing didn't bring back the claim of those who had dismissed it")
	}
}

// gotAll marks all of each wish as received, on its occasion.
func gotAll(wishIDs ...uuid.UUID) []ReceivedWish {
	got := []ReceivedWish{}
	for _, wishID := range wishIDs {
		got = append(got, ReceivedWish{WishID: wishID})
	}
	return got
}

// Undoing tells those who had been told the wish was received, or had
// dismissed their claim, unless they had given the gift.
func TestPutBackWishSaysWhomToTell(t *testing.T) {
	cases := []struct {
		name           string
		early, dismiss bool
		progress       string
		want           int
	}{
		{"early", true, false, models.WishClaimBought, 2},
		{"early and given", true, false, models.WishClaimGiven, 0},
		{"on the occasion", false, false, models.WishClaimBought, 0},
		{"on the occasion, one dismissed", false, true, models.WishClaimPlanned, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupTestDB(t)
			wish, organizer, _, claimID := sharedClaimSetup(t)
			if err := UpdateWishClaimPlan(wish.ID, organizer.ID, WishClaimPlanChange{Progress: &c.progress}); err != nil {
				t.Fatal(err)
			}
			if _, err := ArchiveWishes([]ReceivedWish{{WishID: wish.ID, Early: c.early}}, nil); err != nil {
				t.Fatal(err)
			}
			if c.dismiss {
				if err := DismissArchivedClaim(claimID, organizer.ID); err != nil {
					t.Fatal(err)
				}
			}
			if tell, err := PutBackWish(wish.ID, true, nil); err != nil || len(tell) != c.want {
				t.Errorf("PutBackWish = (%v, %v), want %d to tell", tell, err, c.want)
			}
		})
	}
}

func TestRestoreWishClaim(t *testing.T) {
	setupTestDB(t)
	wish, organizer, partner, claimID := sharedClaimSetup(t)
	if err := RestoreWishClaim(wish.ID, claimID, organizer.ID); !errors.Is(err, ErrArchivedClaimNotFound) {
		t.Errorf("restoring a live claim = %v, want ErrArchivedClaimNotFound", err)
	}
	if err := UpdateWishClaimPlan(wish.ID, organizer.ID, WishClaimPlanChange{Progress: stringPtr(models.WishClaimBought), Contribution: floatPtr(80)}); err != nil {
		t.Fatal(err)
	}
	again := func() {
		t.Helper()
		if _, err := ArchiveWishes(nil, []uuid.UUID{wish.ID}); err != nil {
			t.Fatal(err)
		}
	}
	again()
	if err := RestoreWishClaim(wish.ID, claimID, createTestUser(t).ID); !errors.Is(err, ErrArchivedClaimNotFound) {
		t.Errorf("restoring someone else's claim = %v, want ErrArchivedClaimNotFound", err)
	}
	// Someone else has every unit now.
	other := createTestUser(t)
	if err := claimWish(wish.ID, other.ID, wish.Quantity); err != nil {
		t.Fatal(err)
	}
	if err := RestoreWishClaim(wish.ID, claimID, organizer.ID); !errors.Is(err, ErrWishAlreadyClaimed) {
		t.Errorf("restoring with none left = %v, want ErrWishAlreadyClaimed", err)
	}
	if err := LeaveWishClaim(wish.ID, other.ID); err != nil {
		t.Fatal(err)
	}

	// The organizer has dismissed it: the partner goes on alone.
	if err := DismissArchivedClaim(claimID, organizer.ID); err != nil {
		t.Fatal(err)
	}
	if err := RestoreWishClaim(wish.ID, claimID, partner.ID); err != nil {
		t.Fatal(err)
	}
	claim := claimState(t, claimID)
	if claim.State != models.WishClaimActive || !claim.Enabled || claim.UserID != partner.ID || claim.Progress != models.WishClaimBought || claim.ArchivedAt != nil {
		t.Errorf("claim = %+v, want it live and the partner's, with its plan", claim)
	}
	if isOnClaim(t, wish.ID, organizer.ID) || !isOnClaim(t, wish.ID, partner.ID) {
		t.Error("the wrong people are on the restored claim")
	}

	again()
	if err := claimWish(wish.ID, partner.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := RestoreWishClaim(wish.ID, claimID, partner.ID); !errors.Is(err, ErrAlreadyOnWishClaim) {
		t.Errorf("restoring while on a live claim = %v, want ErrAlreadyOnWishClaim", err)
	}
	if err := LeaveWishClaim(wish.ID, partner.ID); err != nil {
		t.Fatal(err)
	}
	if err := ConfirmClaimGiven(claimID, partner.ID); err != nil {
		t.Fatal(err)
	}
	if err := RestoreWishClaim(wish.ID, claimID, partner.ID); !errors.Is(err, ErrArchivedClaimNotFound) {
		t.Errorf("restoring a gift already given = %v, want ErrArchivedClaimNotFound", err)
	}
}

// Only as many units as are left come back, and two people restoring at once
// can't both take the last one.
func TestRestoreWishClaimUnits(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Wool socks")
	setQuantity := func(quantity int) {
		t.Helper()
		if err := Instance.Model(&models.Wish{}).Where("wishes.id = ?", wish.ID).Update("quantity", quantity).Error; err != nil {
			t.Fatal(err)
		}
	}
	setQuantity(4)
	users := []models.User{createTestUser(t), createTestUser(t)}
	claims := []uuid.UUID{}
	for _, user := range users {
		if err := claimWish(wish.ID, user.ID, 2); err != nil {
			t.Fatal(err)
		}
		claims = append(claims, liveClaimOf(t, wish.ID, user.ID))
	}
	if _, err := ArchiveWishes([]ReceivedWish{{WishID: wish.ID, Quantity: 3, PartID: uuid.New()}}, nil); err != nil {
		t.Fatal(err)
	}

	errs := make([]error, 2)
	var wait sync.WaitGroup
	for i := range users {
		wait.Add(1)
		go func() { defer wait.Done(); errs[i] = RestoreWishClaim(wish.ID, claims[i], users[i].ID) }()
	}
	wait.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("errors = %v, want exactly one claim back", errs)
	}
	for i, err := range errs {
		if err != nil && !errors.Is(err, ErrWishAlreadyClaimed) {
			t.Errorf("error = %v, want ErrWishAlreadyClaimed", err)
		} else if claim := claimState(t, claims[i]); err == nil && claim.Quantity != 1 {
			t.Errorf("restored claim covers %d, want the 1 that is left", claim.Quantity)
		}
	}
}

func TestReceivedPart(t *testing.T) {
	setupTestDB(t)
	wish, organizer, _, claimID := sharedClaimSetup(t)
	if err := Instance.Model(&models.Wish{}).Where("wishes.id = ?", wish.ID).Update("quantity", 3).Error; err != nil {
		t.Fatal(err)
	}
	for _, quantity := range []int{3, 4} {
		if _, err := ArchiveWishes([]ReceivedWish{{WishID: wish.ID, Quantity: quantity, PartID: uuid.New()}}, nil); !errors.Is(err, ErrReceivedQuantity) {
			t.Errorf("a part of %d out of 3 = %v, want ErrReceivedQuantity", quantity, err)
		}
	}
	if !isOnClaim(t, wish.ID, organizer.ID) {
		t.Fatal("a refused part ended the claim")
	}

	partID := uuid.New()
	buyers, err := ArchiveWishes([]ReceivedWish{{WishID: wish.ID, Early: true, Quantity: 1, PartID: partID}}, nil)
	if err != nil || len(buyers[wish.ID]) != 2 {
		t.Fatalf("ArchiveWishes = (%v, %v), want both buyers", buyers, err)
	}
	if rest, _ := GetWishByWishID(wish.ID); rest == nil || rest.Quantity != 2 {
		t.Errorf("the rest = %+v, want 2 still wanted", rest)
	}
	part, err := GetReceivedWish(partID)
	if err != nil || part.Quantity != 1 || part.Name != wish.Name || part.ReceivedFromID == nil || *part.ReceivedFromID != wish.ID {
		t.Fatalf("part = (%+v, %v), want 1 of the wish", part, err)
	}
	if wishlists, err := GetWishlistsOfReceivedWish(partID); err != nil || len(wishlists) != 1 || wishlists[0].ID != wish.WishlistID {
		t.Errorf("lists of the part = (%v, %v), want the wish's", wishlists, err)
	}
	if claim := claimState(t, claimID); claim.ArchiveReason != models.WishClaimWishWantedAgain {
		t.Errorf("claim = %+v, want archived as wanted again", claim)
	}

	if err := ReturnReceivedPart(partID, uuid.New(), 99); !errors.Is(err, ErrWishNotFound) {
		t.Errorf("returning it to an unknown wish = %v, want ErrWishNotFound", err)
	}
	if err := ReturnReceivedPart(partID, wish.ID, 99); err != nil {
		t.Fatal(err)
	}
	if whole, _ := GetWishByWishID(wish.ID); whole == nil || whole.Quantity != 3 {
		t.Errorf("wish = %+v, want 3 wanted again", whole)
	}
	if _, err := GetReceivedWish(partID); !errors.Is(err, ErrReceivedWishNotFound) {
		t.Errorf("the part = %v, want it gone", err)
	}
	if err := ReturnReceivedPart(partID, wish.ID, 99); !errors.Is(err, ErrReceivedWishNotFound) {
		t.Errorf("returning it twice = %v, want ErrReceivedWishNotFound", err)
	}
}

func TestArchiveClaimOfRemovedWish(t *testing.T) {
	for progress, want := range map[string]bool{models.WishClaimPlanned: false, models.WishClaimBought: true, models.WishClaimGiven: true} {
		t.Run(progress, func(t *testing.T) {
			setupTestDB(t)
			wish, organizer, partner, claimID := sharedClaimSetup(t)
			if err := UpdateWishClaimPlan(wish.ID, organizer.ID, WishClaimPlanChange{Progress: &progress}); err != nil {
				t.Fatal(err)
			}
			if archived, err := ArchiveClaimOfRemovedWish(wish.ID, claimID, []uuid.UUID{organizer.ID}); err != nil || archived {
				t.Errorf("with a partner still on it = (%v, %v), want it left alone", archived, err)
			}
			archived, err := ArchiveClaimOfRemovedWish(wish.ID, claimID, []uuid.UUID{organizer.ID, partner.ID})
			if err != nil || archived != want {
				t.Fatalf("ArchiveClaimOfRemovedWish = (%v, %v), want %v", archived, err, want)
			}
			if claim := claimState(t, claimID); want && (claim.ArchiveReason != models.WishClaimWishRemoved || claim.WishName != wish.Name) {
				t.Errorf("claim = %+v, want archived as removed", claim)
			}
		})
	}
}

func TestDeletedUserLeavesTheHistory(t *testing.T) {
	setupTestDB(t)
	wish, organizer, partner, claimID := sharedClaimSetup(t)
	if _, err := ArchiveWishes(gotAll(wish.ID), nil); err != nil {
		t.Fatal(err)
	}
	if err := DismissArchivedClaim(claimID, organizer.ID); err != nil {
		t.Fatal(err)
	}
	if err := LeaveWishClaimsOfUser(organizer.ID); err != nil {
		t.Fatal(err)
	}
	objects, err := GetWishClaimObjects([]models.WishClaim{claimState(t, claimID)})
	if err != nil || len(objects[claimID].Participants) != 1 || objects[claimID].Participants[0].ID != partner.ID {
		t.Errorf("people = (%+v, %v), want the partner alone", objects[claimID].Participants, err)
	}
	// Dismissing had kept the row, which would have brought them back.
	if _, err := PutBackWish(wish.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	if isOnClaim(t, wish.ID, organizer.ID) {
		t.Error("undoing put a deleted account back on the claim")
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
	if _, err := ArchiveWishes(gotAll(received.ID), nil); err != nil {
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
		go func() { defer wait.Done(); _, _ = ArchiveWishes(gotAll(wish.ID), nil) }()
		wait.Wait()
		if isOnClaim(t, wish.ID, buyer.ID) {
			t.Fatal("a received wish has a live claim")
		}
	}
}

func TestReceivedFailsOnDatabaseErrors(t *testing.T) {
	id := uuid.New()
	runClosedDBCases(t, map[string]func() error{
		"ArchiveWishes":              func() error { _, err := ArchiveWishes(gotAll(id), nil); return err },
		"PutBackWish":                func() error { _, err := PutBackWish(id, true, nil); return err },
		"RestoreWishClaim":           func() error { return RestoreWishClaim(id, id, id) },
		"ReturnReceivedPart":         func() error { return ReturnReceivedPart(id, id, 99) },
		"ArchiveClaimOfRemovedWish":  func() error { _, err := ArchiveClaimOfRemovedWish(id, id, []uuid.UUID{id}); return err },
		"DismissArchivedClaim":       func() error { return DismissArchivedClaim(id, id) },
		"leaveArchivedClaims":        func() error { return leaveArchivedClaims(id) },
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
