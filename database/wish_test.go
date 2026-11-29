package database

import (
	"errors"
	"testing"
	"time"

	"aunefyren/poenskelisten/models"

	"github.com/google/uuid"
)

// createWishForOwner inserts an enabled wish owned by ownerID. Unlike the
// category-test helper, it takes a real owner so queries that join on an enabled
// owner (e.g. GetWishesFromWishlist) return the row.
func createWishForOwner(t *testing.T, wishlistID, ownerID uuid.UUID, name string) models.Wish {
	t.Helper()

	wish := models.Wish{
		Name:       name,
		Enabled:    true,
		OwnerID:    ownerID,
		WishlistID: wishlistID,
	}
	wish.ID = uuid.New()

	created, err := CreateWishInDB(wish)
	if err != nil {
		t.Fatalf("failed to create wish: %v", err)
	}
	// Regression guard: the create helper must return the persisted record.
	if created.ID != wish.ID {
		t.Fatalf("expected created wish to carry its ID, got %v", created.ID)
	}

	return created
}

func TestGetWishAndWishlistID(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "A wish")

	got, err := GetWishByWishID(wish.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil || got.ID != wish.ID {
		t.Fatalf("expected to find wish by ID")
	}

	wishlists, err := GetWishlistsByWishID(wish.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(wishlists) != 1 || wishlists[0].ID != wishlist.ID {
		t.Fatalf("expected wishlist %v, got %v", wishlist.ID, wishlists)
	}

	// Unknown wish resolves to (nil, nil), not an error.
	if got, err := GetWishByWishID(uuid.New()); err != nil || got != nil {
		t.Fatalf("expected nil,nil for unknown wish (got=%v err=%v)", got, err)
	}
}

func TestGetWishesFromWishlistRequiresEnabledOwner(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	createWishForOwner(t, wishlist.ID, owner.ID, "One")
	createWishForOwner(t, wishlist.ID, owner.ID, "Two")

	found, wishes, err := GetWishesFromWishlist(wishlist.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !found || len(wishes) != 2 {
		t.Fatalf("expected 2 wishes, got %d (found=%v)", len(wishes), found)
	}

	// Disabling the owner hides their wishes from the listing.
	owner.Enabled = boolPtr(false)
	if _, err := UpdateUserInDB(owner); err != nil {
		t.Fatalf("failed to disable owner: %v", err)
	}
	found, wishes, err = GetWishesFromWishlist(wishlist.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if found || len(wishes) != 0 {
		t.Fatalf("expected no wishes once owner disabled, got %d (found=%v)", len(wishes), found)
	}
}

func TestVerifyUserOwnershipToWish(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	stranger := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Mine")

	if ok, err := VerifyUserOwnershipToWish(owner.ID, wish.ID); err != nil || !ok {
		t.Fatalf("expected owner to own wish (ok=%v err=%v)", ok, err)
	}
	if ok, err := VerifyUserOwnershipToWish(stranger.ID, wish.ID); err != nil || ok {
		t.Fatalf("expected stranger not to own wish (ok=%v err=%v)", ok, err)
	}
}

func TestWishClaimLifecycle(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	claimer := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Claimable")

	// Not claimed to start with.
	if claimed, err := VerifyWishIsClaimed(wish.ID); err != nil || claimed {
		t.Fatalf("expected wish to be unclaimed (claimed=%v err=%v)", claimed, err)
	}

	claim := models.WishClaim{
		WishID:  wish.ID,
		UserID:  claimer.ID,
		Enabled: true,
	}
	claim.ID = uuid.New()
	created, err := CreateWishClaimInDB(claim)
	if err != nil {
		t.Fatalf("failed to create wish claim: %v", err)
	}
	if created.ID != claim.ID {
		t.Fatalf("expected created claim to carry its ID, got %v", created.ID)
	}

	if claimed, err := VerifyWishIsClaimed(wish.ID); err != nil || !claimed {
		t.Fatalf("expected wish to be claimed (claimed=%v err=%v)", claimed, err)
	}
	if ok, err := VerifyUserOwnershipToWishClaimByWish(claimer.ID, wish.ID); err != nil || !ok {
		t.Fatalf("expected claimer to own the claim (ok=%v err=%v)", ok, err)
	}

	claims, err := GetWishClaimFromWish(wish.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(claims) != 1 || claims[0].User.ID != claimer.ID {
		t.Fatalf("expected one claim by the claimer, got %d", len(claims))
	}

	if err := DeleteWishClaimByUserAndWish(wish.ID, claimer.ID); err != nil {
		t.Fatalf("failed to delete claim: %v", err)
	}
	if claimed, err := VerifyWishIsClaimed(wish.ID); err != nil || claimed {
		t.Fatalf("expected wish to be unclaimed after delete (claimed=%v err=%v)", claimed, err)
	}
}

// Unclaiming disables the claim row rather than deleting it, so after a
// re-claim there's an old disabled row next to the new one. Unclaiming again
// must only touch the live row.
func TestDeleteWishClaimAfterReclaim(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	claimer := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Reclaimable")

	for round := 1; round <= 2; round++ {
		claim := models.WishClaim{WishID: wish.ID, UserID: claimer.ID, Enabled: true}
		claim.ID = uuid.New()
		if _, err := CreateWishClaimInDB(claim); err != nil {
			t.Fatalf("round %d: failed to create wish claim: %v", round, err)
		}
		if err := DeleteWishClaimByUserAndWish(wish.ID, claimer.ID); err != nil {
			t.Fatalf("round %d: failed to delete claim: %v", round, err)
		}
		if claimed, err := VerifyWishIsClaimed(wish.ID); err != nil || claimed {
			t.Fatalf("round %d: expected wish to be unclaimed (claimed=%v err=%v)", round, claimed, err)
		}
	}
}

// Two claims checked at once both find the wish free; the second insert is
// turned away by the index rather than stored next to the first.
func TestCreateWishClaimInDBRefusesASecondLiveClaim(t *testing.T) {
	setupTestDB(t)
	owner, first, second := createTestUser(t), createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Contested")

	claim := models.WishClaim{WishID: wish.ID, UserID: first.ID, Enabled: true}
	claim.ID = uuid.New()
	if _, err := CreateWishClaimInDB(claim); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	rival := models.WishClaim{WishID: wish.ID, UserID: second.ID, Enabled: true}
	rival.ID = uuid.New()
	if _, err := CreateWishClaimInDB(rival); !errors.Is(err, ErrWishAlreadyClaimed) {
		t.Fatalf("second claim err = %v, want ErrWishAlreadyClaimed", err)
	}

	// Once released, the wish can be claimed again.
	if err := DeleteWishClaimByUserAndWish(wish.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	rival.ID = uuid.New()
	if _, err := CreateWishClaimInDB(rival); err != nil {
		t.Errorf("claim after release: %v", err)
	}
}

// The index can only be added once the claims that would break it are gone:
// all but the oldest live claim of a wish, and those of disabled accounts.
func TestEnsureOneClaimPerWishReleasesConflictingClaims(t *testing.T) {
	setupTestDB(t)
	if err := Instance.Exec("DROP INDEX idx_wish_claims_one_live").Error; err != nil {
		t.Fatalf("failed to drop the index: %v", err)
	}
	owner, first, second, gone := createTestUser(t), createTestUser(t), createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	twice := createWishForOwner(t, wishlist.ID, owner.ID, "Claimed twice")
	orphaned := createWishForOwner(t, wishlist.ID, owner.ID, "Claimed by a deleted account")

	seed := func(wishID, userID uuid.UUID, at time.Time) uuid.UUID {
		claim := models.WishClaim{WishID: wishID, UserID: userID, Enabled: true}
		claim.ID = uuid.New()
		claim.CreatedAt = at
		if err := Instance.Create(&claim).Error; err != nil {
			t.Fatalf("failed to seed claim: %v", err)
		}
		return claim.ID
	}
	now := time.Now()
	oldest := seed(twice.ID, first.ID, now.Add(-time.Hour))
	newer := seed(twice.ID, second.ID, now)
	ofDeleted := seed(orphaned.ID, gone.ID, now)
	if err := Instance.Model(&models.User{}).Where("id = ?", gone.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}

	for round := 1; round <= 2; round++ {
		if err := EnsureOneClaimPerWish(); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
	}
	for id, want := range map[uuid.UUID]bool{oldest: true, newer: false, ofDeleted: false} {
		var claim models.WishClaim
		if err := Instance.Where("id = ?", id).First(&claim).Error; err != nil {
			t.Fatal(err)
		}
		if claim.Enabled != want {
			t.Errorf("claim %s enabled = %v, want %v", id, claim.Enabled, want)
		}
	}
	claim := models.WishClaim{WishID: orphaned.ID, UserID: second.ID, Enabled: true}
	claim.ID = uuid.New()
	if _, err := CreateWishClaimInDB(claim); err != nil {
		t.Errorf("the deleted account's wish can't be claimed: %v", err)
	}
	claim = models.WishClaim{WishID: twice.ID, UserID: second.ID, Enabled: true}
	claim.ID = uuid.New()
	if _, err := CreateWishClaimInDB(claim); !errors.Is(err, ErrWishAlreadyClaimed) {
		t.Errorf("claim on a claimed wish err = %v, want ErrWishAlreadyClaimed", err)
	}
}

func TestDisableWishClaimsOfUser(t *testing.T) {
	setupTestDB(t)
	owner, claimer := createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Released")
	claim := models.WishClaim{WishID: wish.ID, UserID: claimer.ID, Enabled: true}
	claim.ID = uuid.New()
	if _, err := CreateWishClaimInDB(claim); err != nil {
		t.Fatal(err)
	}
	if err := DisableWishClaimsOfUser(claimer.ID); err != nil {
		t.Fatal(err)
	}
	if mine, err := VerifyUserOwnershipToWishClaimByWish(claimer.ID, wish.ID); err != nil || mine {
		t.Errorf("claim still live (mine=%v, err=%v)", mine, err)
	}
}

func TestUpdateWishInDB(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Original")

	wish.Name = "Updated name"
	wish.Note = "Updated note"
	if _, err := UpdateWishInDB(wish); err != nil {
		t.Fatalf("UpdateWishInDB returned error: %v", err)
	}

	got, err := GetWishByWishID(wish.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil || got.Name != "Updated name" || got.Note != "Updated note" {
		t.Fatalf("wish not updated, got %+v", got)
	}
}

func TestCreateWishInDBFailure(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	if err := Instance.Migrator().DropTable(&models.Wish{}); err != nil {
		t.Fatalf("failed to drop wishes table: %v", err)
	}

	wish := models.Wish{Name: "Test", Enabled: true, OwnerID: owner.ID, WishlistID: wishlist.ID}
	wish.ID = uuid.New()
	if _, err := CreateWishInDB(wish); err == nil {
		t.Error("expected an error when the wishes table is unavailable")
	}
}

func TestCreateWishClaimInDBFailure(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Test")
	if err := Instance.Migrator().DropTable(&models.WishClaim{}); err != nil {
		t.Fatalf("failed to drop wish_claims table: %v", err)
	}

	claim := models.WishClaim{WishID: wish.ID, UserID: owner.ID, Enabled: true}
	claim.ID = uuid.New()
	if _, err := CreateWishClaimInDB(claim); err == nil {
		t.Error("expected an error when the wish_claims table is unavailable")
	}
}

func TestWishQueriesFailOnClosedDB(t *testing.T) {
	runClosedDBCases(t, map[string]func() error{
		"GetWishlistsByWishID": func() error {
			_, err := GetWishlistsByWishID(uuid.New())
			return err
		},
		"GetWishPlacements": func() error {
			_, err := GetWishPlacements(uuid.New())
			return err
		},
		"GetWishOnWishlist": func() error {
			_, err := GetWishOnWishlist(uuid.New(), uuid.New())
			return err
		},
		"AddWishToWishlist": func() error {
			return AddWishToWishlist(uuid.New(), uuid.New(), nil)
		},
		"RemoveWishFromWishlist": func() error {
			return RemoveWishFromWishlist(uuid.New(), uuid.New())
		},
		"GetWishIDsOnlyOnWishlist": func() error {
			_, err := GetWishIDsOnlyOnWishlist(uuid.New())
			return err
		},
		"GetWishByWishID": func() error {
			_, err := GetWishByWishID(uuid.New())
			return err
		},
		"UpdateWishInDB": func() error {
			_, err := UpdateWishInDB(models.Wish{})
			return err
		},
		"GetWishesFromWishlist": func() error {
			_, _, err := GetWishesFromWishlist(uuid.New())
			return err
		},
		"GetWishClaimFromWish": func() error {
			_, err := GetWishClaimFromWish(uuid.New())
			return err
		},
		"VerifyUserOwnershipToWish": func() error {
			_, err := VerifyUserOwnershipToWish(uuid.New(), uuid.New())
			return err
		},
		"VerifyUserOwnershipToWishClaimByWish": func() error {
			_, err := VerifyUserOwnershipToWishClaimByWish(uuid.New(), uuid.New())
			return err
		},
		"VerifyWishIsClaimed": func() error {
			_, err := VerifyWishIsClaimed(uuid.New())
			return err
		},
		"DeleteWishClaimByUserAndWish": func() error {
			return DeleteWishClaimByUserAndWish(uuid.New(), uuid.New())
		},
		"CreateWishInDB": func() error {
			_, err := CreateWishInDB(models.Wish{})
			return err
		},
		"CreateWishClaimInDB": func() error {
			_, err := CreateWishClaimInDB(models.WishClaim{})
			return err
		},
	})
}

func TestGetWishIDsOnlyOnWishlist(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	other := createTestWishlist(t, owner.ID)
	deletedList := createTestWishlist(t, owner.ID)
	enabled := createWishForOwner(t, wishlist.ID, owner.ID, "Enabled")
	disabled := createWishForOwner(t, wishlist.ID, owner.ID, "Disabled")
	disabled.Enabled = false
	if _, err := UpdateWishInDB(disabled); err != nil {
		t.Fatalf("failed to disable wish: %v", err)
	}
	createWishForOwner(t, other.ID, owner.ID, "Other wishlist")

	// A wish also on a live list keeps its files; one also on a deleted list
	// doesn't.
	shared := createWishForOwner(t, wishlist.ID, owner.ID, "Shared")
	if err := AddWishToWishlist(shared.ID, other.ID, nil); err != nil {
		t.Fatalf("failed to share wish: %v", err)
	}
	alsoOnDeleted := createWishForOwner(t, wishlist.ID, owner.ID, "Also on deleted")
	if err := AddWishToWishlist(alsoOnDeleted.ID, deletedList.ID, nil); err != nil {
		t.Fatalf("failed to share wish: %v", err)
	}
	if err := DeleteWishlist(deletedList.ID); err != nil {
		t.Fatalf("failed to delete wishlist: %v", err)
	}

	wishIDs, err := GetWishIDsOnlyOnWishlist(wishlist.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := map[uuid.UUID]bool{}
	for _, id := range wishIDs {
		got[id] = true
	}
	if len(wishIDs) != 3 || !got[enabled.ID] || !got[disabled.ID] || !got[alsoOnDeleted.ID] {
		t.Errorf("GetWishIDsOnlyOnWishlist() = %v, want exactly %v, %v and %v", wishIDs, enabled.ID, disabled.ID, alsoOnDeleted.ID)
	}
}

func TestWishLookupsWithNoMatch(t *testing.T) {
	setupTestDB(t)
	missing := uuid.New()

	if wishlists, err := GetWishlistsByWishID(missing); err != nil || wishlists == nil || len(wishlists) != 0 {
		t.Errorf("GetWishlistsByWishID = (%v, %v), want an empty non-nil slice", wishlists, err)
	}
	if wish, err := GetWishOnWishlist(missing, uuid.New()); err != nil || wish != nil {
		t.Errorf("GetWishOnWishlist = (%v, %v), want (nil, nil)", wish, err)
	}
	if err := RemoveWishFromWishlist(missing, uuid.New()); !errors.Is(err, ErrWishNotOnWishlist) {
		t.Errorf("RemoveWishFromWishlist = %v, want ErrWishNotOnWishlist", err)
	}
	if claims, err := GetWishClaimFromWish(missing); err != nil || claims == nil || len(claims) != 0 {
		t.Errorf("GetWishClaimFromWish = (%v, %v), want an empty non-nil slice", claims, err)
	}
	if owns, err := VerifyUserOwnershipToWishClaimByWish(uuid.New(), missing); err != nil || owns {
		t.Errorf("VerifyUserOwnershipToWishClaimByWish = (%v, %v), want (false, nil)", owns, err)
	}
	if err := DeleteWishClaimByUserAndWish(missing, uuid.New()); err == nil {
		t.Error("DeleteWishClaimByUserAndWish: expected error when no claim matches")
	}
}

func TestGetWishClaimFromWishClaimerLookupFails(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	claimer := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "wish")
	claim := models.WishClaim{WishID: wish.ID, UserID: claimer.ID, Enabled: true}
	claim.ID = uuid.New()
	if _, err := CreateWishClaimInDB(claim); err != nil {
		t.Fatalf("CreateWishClaimInDB error: %v", err)
	}
	// The claim query runs against wish_claims; only the follow-up user lookup
	// hits the users table.
	injectFault(t, "query", "users", 0)

	if claims, err := GetWishClaimFromWish(wish.ID); !errors.Is(err, errInjected) || len(claims) != 0 {
		t.Fatalf("got (%v, %v), want no claims and the injected fault", claims, err)
	}
}

func TestWishCreatesRejectWrongRowCount(t *testing.T) {
	setupTestDB(t)
	forceRowsAffected(t, "create", "wishes", 0)
	forceRowsAffected(t, "create", "wish_claims", 0)

	wish := models.Wish{Name: "w", Enabled: true, OwnerID: uuid.New(), WishlistID: uuid.New()}
	wish.ID = uuid.New()
	if _, err := CreateWishInDB(wish); err == nil || err.Error() != "Wish not added to database." {
		t.Errorf("CreateWishInDB error = %v, want \"Wish not added to database.\"", err)
	}
	claim := models.WishClaim{WishID: uuid.New(), UserID: uuid.New(), Enabled: true}
	claim.ID = uuid.New()
	if _, err := CreateWishClaimInDB(claim); err == nil || err.Error() != "WishClaim not added to database." {
		t.Errorf("CreateWishClaimInDB error = %v, want \"WishClaim not added to database.\"", err)
	}
}

// wishPlacements returns every placement of a wish, so tests can check the
// rows themselves rather than what the read functions make of them.
func wishPlacements(t *testing.T, wishID uuid.UUID) []models.WishlistWish {
	t.Helper()
	var placements []models.WishlistWish
	if err := Instance.Where("wishlist_wishes.wish_id = ?", wishID).Find(&placements).Error; err != nil {
		t.Fatalf("failed to read placements: %v", err)
	}
	return placements
}

func TestCreateWishInDBPlacesTheWish(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	categoryID := uuid.New()

	wish := models.Wish{Name: "Placed", Enabled: true, OwnerID: owner.ID, WishlistID: wishlist.ID, CategoryID: &categoryID}
	wish.ID = uuid.New()
	if _, err := CreateWishInDB(wish); err != nil {
		t.Fatalf("CreateWishInDB error: %v", err)
	}

	placements := wishPlacements(t, wish.ID)
	if len(placements) != 1 {
		t.Fatalf("got %d placements, want 1", len(placements))
	}
	if placements[0].WishlistID != wishlist.ID || placements[0].CategoryID == nil || *placements[0].CategoryID != categoryID {
		t.Errorf("placement = %+v, want wishlist %v with category %v", placements[0], wishlist.ID, categoryID)
	}
}

// A wish that couldn't be placed would be on no list, so the wish itself
// must not be stored either.
func TestCreateWishInDBRollsBackWithoutPlacement(t *testing.T) {
	setupTestDB(t)
	injectFault(t, "create", "wishlist_wishes", 0)

	wish := models.Wish{Name: "Unplaced", Enabled: true, OwnerID: uuid.New(), WishlistID: uuid.New()}
	wish.ID = uuid.New()
	if _, err := CreateWishInDB(wish); !errors.Is(err, errInjected) {
		t.Fatalf("CreateWishInDB error = %v, want the injected fault", err)
	}
	if found, err := GetWishByWishID(wish.ID); err != nil || found != nil {
		t.Errorf("GetWishByWishID = (%v, %v), want the wish rolled back", found, err)
	}
}

func TestUpdateWishInDBMovesThePlacementCategory(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Recategorised")

	categoryID := uuid.New()
	wish.CategoryID = &categoryID
	if _, err := UpdateWishInDB(wish); err != nil {
		t.Fatalf("UpdateWishInDB error: %v", err)
	}
	if placements := wishPlacements(t, wish.ID); len(placements) != 1 || placements[0].CategoryID == nil || *placements[0].CategoryID != categoryID {
		t.Fatalf("placements = %+v, want one in category %v", placements, categoryID)
	}

	wish.CategoryID = nil
	if _, err := UpdateWishInDB(wish); err != nil {
		t.Fatalf("UpdateWishInDB error: %v", err)
	}
	if placements := wishPlacements(t, wish.ID); len(placements) != 1 || placements[0].CategoryID != nil {
		t.Errorf("placements = %+v, want one without a category", placements)
	}
}

func TestUpdateWishInDBFailures(t *testing.T) {
	for _, table := range []string{"wishes", "wishlist_wishes"} {
		t.Run(table, func(t *testing.T) {
			setupTestDB(t)
			owner := createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			wish := createWishForOwner(t, wishlist.ID, owner.ID, "Original name")
			injectFault(t, "update", table, 0)

			wish.Name = "Changed name"
			if _, err := UpdateWishInDB(wish); !errors.Is(err, errInjected) {
				t.Fatalf("UpdateWishInDB error = %v, want the injected fault", err)
			}
			if stored, err := GetWishByWishID(wish.ID); err != nil || stored == nil || stored.Name != "Original name" {
				t.Errorf("stored wish = (%v, %v), want the original name kept", stored, err)
			}
		})
	}
}

// The lists read placements, not wishes.wishlist_id: a wish whose placement
// is gone is on no list, whatever the column says.
func TestWishlistReadsGoThroughPlacements(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Unplaced later")

	if err := Instance.Unscoped().Where("wishlist_wishes.wish_id = ?", wish.ID).Delete(&models.WishlistWish{}).Error; err != nil {
		t.Fatalf("failed to remove placement: %v", err)
	}

	if _, wishes, err := GetWishesFromWishlist(wishlist.ID); err != nil || len(wishes) != 0 {
		t.Errorf("GetWishesFromWishlist = (%v, %v), want no wishes", wishes, err)
	}
	if ids, err := GetWishIDsOnlyOnWishlist(wishlist.ID); err != nil || len(ids) != 0 {
		t.Errorf("GetWishIDsOnlyOnWishlist = (%v, %v), want no IDs", ids, err)
	}
	if wishlists, err := GetWishlistsByWishID(wish.ID); err != nil || len(wishlists) != 0 {
		t.Errorf("GetWishlistsByWishID = (%v, %v), want none", wishlists, err)
	}
	if onList, err := GetWishOnWishlist(wish.ID, wishlist.ID); err != nil || onList != nil {
		t.Errorf("GetWishOnWishlist = (%v, %v), want nil", onList, err)
	}
	if unique, err := VerifyUniqueWishNameInWishlist(wish.Name, wishlist.ID); err != nil || !unique {
		t.Errorf("VerifyUniqueWishNameInWishlist = (%v, %v), want the name free", unique, err)
	}
	if unique, err := VerifyUniqueWishNameInWishlistExcludingWish(wish.Name, wishlist.ID, uuid.New()); err != nil || !unique {
		t.Errorf("VerifyUniqueWishNameInWishlistExcludingWish = (%v, %v), want the name free", unique, err)
	}
	if unique, err := VerifyUniqueWishNameInWishlistIgnoringCase(wish.Name, wishlist.ID, uuid.Nil); err != nil || !unique {
		t.Errorf("VerifyUniqueWishNameInWishlistIgnoringCase = (%v, %v), want the name free", unique, err)
	}
}

func TestWishPlacementIsUniquePerWishlist(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Placed once")

	duplicate := models.WishlistWish{WishlistID: wishlist.ID, WishID: wish.ID}
	duplicate.ID = uuid.New()
	if err := Instance.Create(&duplicate).Error; err == nil {
		t.Error("expected a second placement on the same wishlist to be refused")
	}
}

func TestEnsureWishPlacements(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	categoryID := uuid.New()

	// Stored the way an older version stored wishes: no placement.
	legacy := models.Wish{Name: "Legacy wish", Enabled: true, OwnerID: owner.ID, WishlistID: wishlist.ID, CategoryID: &categoryID}
	legacy.ID = uuid.New()
	if err := Instance.Create(&legacy).Error; err != nil {
		t.Fatalf("failed to create legacy wish: %v", err)
	}
	listless := models.Wish{Name: "Listless wish", Enabled: true, OwnerID: owner.ID}
	listless.ID = uuid.New()
	if err := Instance.Create(&listless).Error; err != nil {
		t.Fatalf("failed to create listless wish: %v", err)
	}
	// Placed already, but an older version has since moved its category.
	current := createWishForOwner(t, wishlist.ID, owner.ID, "Current wish")
	if err := Instance.Exec("UPDATE wishes SET category_id = ? WHERE id = ?", categoryID, current.ID).Error; err != nil {
		t.Fatalf("failed to move category: %v", err)
	}

	for run := 1; run <= 2; run++ {
		if err := EnsureWishPlacements(); err != nil {
			t.Fatalf("run %d: EnsureWishPlacements error: %v", run, err)
		}
		for _, wish := range []models.Wish{legacy, current} {
			placements := wishPlacements(t, wish.ID)
			if len(placements) != 1 || placements[0].WishlistID != wishlist.ID || placements[0].CategoryID == nil || *placements[0].CategoryID != categoryID {
				t.Errorf("run %d: placements of %q = %+v, want one on %v in category %v", run, wish.Name, placements, wishlist.ID, categoryID)
			}
		}
		if placements := wishPlacements(t, listless.ID); len(placements) != 0 {
			t.Errorf("run %d: wish without a wishlist got placements %+v", run, placements)
		}
	}

	if _, wishes, err := GetWishesFromWishlist(wishlist.ID); err != nil || len(wishes) != 2 {
		t.Errorf("GetWishesFromWishlist = (%d wishes, %v), want both placed wishes", len(wishes), err)
	}
}

func TestEnsureWishPlacementsFailures(t *testing.T) {
	cases := []struct {
		name  string
		kind  string
		table string
	}{
		{name: "find unplaced wishes", kind: "query", table: "wishes"},
		{name: "store placements", kind: "create", table: "wishlist_wishes"},
		{name: "copy categories", kind: "raw", table: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupTestDB(t)
			legacy := models.Wish{Name: "Legacy wish", Enabled: true, OwnerID: uuid.New(), WishlistID: uuid.New()}
			legacy.ID = uuid.New()
			if err := Instance.Create(&legacy).Error; err != nil {
				t.Fatalf("failed to create legacy wish: %v", err)
			}
			injectFault(t, tc.kind, tc.table, 0)

			if err := EnsureWishPlacements(); !errors.Is(err, errInjected) {
				t.Errorf("EnsureWishPlacements error = %v, want the injected fault", err)
			}
		})
	}
}

// wishCategory adds a category to a wishlist for the placement tests.
func wishCategory(t *testing.T, wishlistID, ownerID uuid.UUID) models.WishCategory {
	t.Helper()
	category := models.WishCategory{Name: "Category " + uuid.NewString(), WishlistID: wishlistID, OwnerID: ownerID, Enabled: true}
	category.ID = uuid.New()
	if err := CreateWishCategoryInDB(category); err != nil {
		t.Fatalf("failed to create category: %v", err)
	}
	return category
}

// storedWishColumns reads the wishes.wishlist_id and wishes.category_id an
// older version reads.
func storedWishColumns(t *testing.T, wishID uuid.UUID) models.Wish {
	t.Helper()
	var stored models.Wish
	if err := Instance.Where("wishes.id = ?", wishID).First(&stored).Error; err != nil {
		t.Fatalf("failed to read wish: %v", err)
	}
	return stored
}

// A wish on two lists shows on both, each with its own category, and the
// lookups by wish see both lists.
func TestWishOnSeveralWishlists(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	first := createTestWishlist(t, owner.ID)
	second := createTestWishlist(t, owner.ID)
	firstCategory := wishCategory(t, first.ID, owner.ID)
	secondCategory := wishCategory(t, second.ID, owner.ID)

	wish := models.Wish{Name: "Shared wish", Enabled: true, OwnerID: owner.ID, WishlistID: first.ID, CategoryID: &firstCategory.ID}
	wish.ID = uuid.New()
	if _, err := CreateWishInDB(wish); err != nil {
		t.Fatalf("failed to create wish: %v", err)
	}
	if err := AddWishToWishlist(wish.ID, second.ID, &secondCategory.ID); err != nil {
		t.Fatalf("AddWishToWishlist error: %v", err)
	}
	if err := AddWishToWishlist(wish.ID, second.ID, nil); !errors.Is(err, ErrWishAlreadyOnWishlist) {
		t.Errorf("second AddWishToWishlist error = %v, want ErrWishAlreadyOnWishlist", err)
	}

	for _, tc := range []struct {
		wishlist models.Wishlist
		category uuid.UUID
	}{{first, firstCategory.ID}, {second, secondCategory.ID}} {
		_, wishes, err := GetWishesFromWishlist(tc.wishlist.ID)
		if err != nil || len(wishes) != 1 {
			t.Fatalf("GetWishesFromWishlist(%v) = (%v, %v), want the wish", tc.wishlist.ID, wishes, err)
		}
		if wishes[0].WishlistID != tc.wishlist.ID || wishes[0].CategoryID == nil || *wishes[0].CategoryID != tc.category {
			t.Errorf("wish read through %v carries (%v, %v), want that list and its category", tc.wishlist.ID, wishes[0].WishlistID, wishes[0].CategoryID)
		}

		onList, err := GetWishOnWishlist(wish.ID, tc.wishlist.ID)
		if err != nil || onList == nil || onList.WishlistID != tc.wishlist.ID || onList.CategoryID == nil || *onList.CategoryID != tc.category {
			t.Errorf("GetWishOnWishlist(%v) = (%+v, %v), want that list's placement", tc.wishlist.ID, onList, err)
		}
	}

	wishlists, err := GetWishlistsByWishID(wish.ID)
	if err != nil || len(wishlists) != 2 || wishlists[0].ID != first.ID || wishlists[1].ID != second.ID {
		t.Errorf("GetWishlistsByWishID = (%v, %v), want both lists in placement order", wishlists, err)
	}

	// A deleted wishlist no longer counts, but its placement is kept.
	if err := DeleteWishlist(first.ID); err != nil {
		t.Fatalf("failed to delete wishlist: %v", err)
	}
	if wishlists, err := GetWishlistsByWishID(wish.ID); err != nil || len(wishlists) != 1 || wishlists[0].ID != second.ID {
		t.Errorf("GetWishlistsByWishID after a delete = (%v, %v), want only the live list", wishlists, err)
	}
	if onList, err := GetWishOnWishlist(wish.ID, first.ID); err != nil || onList != nil {
		t.Errorf("GetWishOnWishlist on a deleted list = (%v, %v), want nil", onList, err)
	}
	if placements, err := GetWishPlacements(wish.ID); err != nil || len(placements) != 2 {
		t.Errorf("GetWishPlacements = (%v, %v), want both placements", placements, err)
	}
}

// Saving a wish read through its second list changes that list's category
// and leaves the columns that mirror the first placement alone.
func TestUpdateWishInDBThroughASecondWishlist(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	first := createTestWishlist(t, owner.ID)
	second := createTestWishlist(t, owner.ID)
	secondCategory := wishCategory(t, second.ID, owner.ID)
	wish := createWishForOwner(t, first.ID, owner.ID, "Shared wish")
	if err := AddWishToWishlist(wish.ID, second.ID, nil); err != nil {
		t.Fatalf("AddWishToWishlist error: %v", err)
	}

	onSecond, err := GetWishOnWishlist(wish.ID, second.ID)
	if err != nil || onSecond == nil {
		t.Fatalf("GetWishOnWishlist = (%v, %v)", onSecond, err)
	}
	onSecond.Name = "Renamed wish"
	onSecond.CategoryID = &secondCategory.ID
	if _, err := UpdateWishInDB(*onSecond); err != nil {
		t.Fatalf("UpdateWishInDB error: %v", err)
	}

	stored := storedWishColumns(t, wish.ID)
	if stored.Name != "Renamed wish" || stored.WishlistID != first.ID || stored.CategoryID != nil {
		t.Errorf("stored wish = (%q, %v, %v), want the new name and the first placement mirrored", stored.Name, stored.WishlistID, stored.CategoryID)
	}
	if onSecond, _ := GetWishOnWishlist(wish.ID, second.ID); onSecond == nil || onSecond.CategoryID == nil || *onSecond.CategoryID != secondCategory.ID {
		t.Errorf("second placement = %+v, want its new category", onSecond)
	}
}

// Taking a wish off its first list points the mirrored columns at the next.
func TestRemoveWishFromWishlist(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	first := createTestWishlist(t, owner.ID)
	second := createTestWishlist(t, owner.ID)
	secondCategory := wishCategory(t, second.ID, owner.ID)
	wish := createWishForOwner(t, first.ID, owner.ID, "Shared wish")
	if err := AddWishToWishlist(wish.ID, second.ID, &secondCategory.ID); err != nil {
		t.Fatalf("AddWishToWishlist error: %v", err)
	}

	if err := RemoveWishFromWishlist(wish.ID, first.ID); err != nil {
		t.Fatalf("RemoveWishFromWishlist error: %v", err)
	}
	if _, wishes, err := GetWishesFromWishlist(first.ID); err != nil || len(wishes) != 0 {
		t.Errorf("first list = (%v, %v), want no wishes", wishes, err)
	}
	stored := storedWishColumns(t, wish.ID)
	if stored.WishlistID != second.ID || stored.CategoryID == nil || *stored.CategoryID != secondCategory.ID {
		t.Errorf("mirrored columns = (%v, %v), want the second placement", stored.WishlistID, stored.CategoryID)
	}

	// The placement is hard-deleted, so the wish can go back on the list.
	if err := AddWishToWishlist(wish.ID, first.ID, nil); err != nil {
		t.Errorf("AddWishToWishlist after a removal error: %v", err)
	}
	if err := RemoveWishFromWishlist(wish.ID, uuid.New()); !errors.Is(err, ErrWishNotOnWishlist) {
		t.Errorf("RemoveWishFromWishlist off a list it isn't on = %v, want ErrWishNotOnWishlist", err)
	}
}

func TestPlacementWritesFail(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	first := createTestWishlist(t, owner.ID)
	second := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, first.ID, owner.ID, "Shared wish")
	if err := AddWishToWishlist(wish.ID, second.ID, nil); err != nil {
		t.Fatalf("AddWishToWishlist error: %v", err)
	}

	t.Run("mirror read", func(t *testing.T) {
		injectFault(t, "query", "wishlist_wishes", 0)
		if err := RemoveWishFromWishlist(wish.ID, second.ID); !errors.Is(err, errInjected) {
			t.Errorf("RemoveWishFromWishlist error = %v, want the injected fault", err)
		}
	})
	if wishlists, _ := GetWishlistsByWishID(wish.ID); len(wishlists) != 2 {
		t.Errorf("a failed removal left %d lists, want it rolled back to 2", len(wishlists))
	}

	t.Run("add", func(t *testing.T) {
		forceRowsAffected(t, "create", "wishlist_wishes", 0)
		if err := AddWishToWishlist(wish.ID, createTestWishlist(t, owner.ID).ID, nil); err == nil {
			t.Error("AddWishToWishlist: expected an error when no row is stored")
		}
	})
	t.Run("placements read", func(t *testing.T) {
		injectFault(t, "query", "wishlist_wishes", 0)
		if _, _, err := GetWishesFromWishlist(first.ID); !errors.Is(err, errInjected) {
			t.Errorf("GetWishesFromWishlist error = %v, want the injected fault", err)
		}
	})
	t.Run("wish read", func(t *testing.T) {
		injectFault(t, "query", "wishes", 0)
		if _, err := GetWishOnWishlist(wish.ID, first.ID); !errors.Is(err, errInjected) {
			t.Errorf("GetWishOnWishlist error = %v, want the injected fault", err)
		}
	})
}

func TestCreateWishOnWishlists(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	first := createTestWishlist(t, owner.ID)
	second := createTestWishlist(t, owner.ID)
	category := wishCategory(t, first.ID, owner.ID)

	wish := models.Wish{Name: "On two lists", Enabled: true, OwnerID: owner.ID, WishlistID: first.ID, CategoryID: &category.ID}
	wish.ID = uuid.New()
	if _, err := CreateWishOnWishlists(wish, []uuid.UUID{second.ID}); err != nil {
		t.Fatalf("CreateWishOnWishlists error: %v", err)
	}
	if onFirst, _ := GetWishOnWishlist(wish.ID, first.ID); onFirst == nil || onFirst.CategoryID == nil || *onFirst.CategoryID != category.ID {
		t.Errorf("wish on the first list = %+v, want its category", onFirst)
	}
	if onSecond, _ := GetWishOnWishlist(wish.ID, second.ID); onSecond == nil || onSecond.CategoryID != nil {
		t.Errorf("wish on the second list = %+v, want it without a category", onSecond)
	}

	// A placement that can't be stored leaves no wish behind.
	broken := models.Wish{Name: "Half placed", Enabled: true, OwnerID: owner.ID, WishlistID: first.ID}
	broken.ID = uuid.New()
	if _, err := CreateWishOnWishlists(broken, []uuid.UUID{second.ID, second.ID}); err == nil {
		t.Fatal("CreateWishOnWishlists: expected an error for a repeated wishlist")
	}
	if stored, err := GetWishByWishID(broken.ID); err != nil || stored != nil {
		t.Errorf("wish after a failed create = (%v, %v), want none", stored, err)
	}
	if placements := wishPlacements(t, broken.ID); len(placements) != 0 {
		t.Errorf("placements after a failed create = %v, want none", placements)
	}
}
