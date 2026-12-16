package database

import (
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"aunefyren/poenskelisten/models"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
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

// claimWish stores a claim of units of a wish by userID.
func claimWish(wishID, userID uuid.UUID, units int) error {
	claim := models.WishClaim{WishID: wishID, UserID: userID, Quantity: units}
	claim.ID = uuid.New()
	_, err := CreateWishClaimInDB(claim, nil)
	return err
}

// isOnClaim reports whether a user is on a live claim of a wish.
func isOnClaim(t *testing.T, wishID, userID uuid.UUID) bool {
	t.Helper()
	claim, err := claimOfUser(Instance, wishID, userID)
	if err != nil {
		t.Fatalf("failed to look the claim up: %v", err)
	}
	return claim != nil
}

// setWishQuantity sets how many units of a wish its owner wants.
func setWishQuantity(t *testing.T, wishID uuid.UUID, quantity int) {
	t.Helper()
	if err := Instance.Model(&models.Wish{}).Where("wishes.id = ?", wishID).Update("quantity", quantity).Error; err != nil {
		t.Fatalf("failed to set the quantity: %v", err)
	}
}

func TestWishClaimLifecycle(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	claimer := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Claimable")

	if claims, err := GetWishClaimFromWish(wish.ID); err != nil || len(claims) != 0 {
		t.Fatalf("expected no claims to start with, got (%v, %v)", claims, err)
	}

	claim := models.WishClaim{WishID: wish.ID, UserID: claimer.ID}
	claim.ID = uuid.New()
	created, err := CreateWishClaimInDB(claim, nil)
	if err != nil {
		t.Fatalf("failed to create wish claim: %v", err)
	}
	if created.ID != claim.ID || created.Quantity != 1 || created.State != models.WishClaimActive || !created.Enabled {
		t.Fatalf("created claim = %+v, want its ID, 1 unit, active and enabled", created)
	}
	if !isOnClaim(t, wish.ID, claimer.ID) {
		t.Fatal("expected the claimer to be on the claim")
	}

	claims, err := GetWishClaimFromWish(wish.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(claims) != 1 || claims[0].User.ID != claimer.ID || claims[0].Quantity != 1 ||
		len(claims[0].Participants) != 1 || claims[0].Participants[0].ID != claimer.ID {
		t.Fatalf("claims = %+v, want one claim of 1 unit with the claimer alone on it", claims)
	}

	if err := LeaveWishClaim(wish.ID, claimer.ID); err != nil {
		t.Fatalf("failed to leave the claim: %v", err)
	}
	if claims, err := GetWishClaimFromWish(wish.ID); err != nil || len(claims) != 0 {
		t.Fatalf("expected no claims after leaving, got (%v, %v)", claims, err)
	}
	var released models.WishClaim
	if err := Instance.Where("wish_claims.id = ?", claim.ID).First(&released).Error; err != nil {
		t.Fatal(err)
	}
	if released.State != models.WishClaimReleased || released.Enabled {
		t.Errorf("left claim state = %q, enabled = %v; want released and disabled", released.State, released.Enabled)
	}
}

// A released claim stays as history, so after a re-claim there's an old
// released row next to the new one. Leaving again must only touch the live
// row.
func TestLeaveWishClaimAfterReclaim(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	claimer := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Reclaimable")

	for round := 1; round <= 2; round++ {
		if err := claimWish(wish.ID, claimer.ID, 1); err != nil {
			t.Fatalf("round %d: failed to create wish claim: %v", round, err)
		}
		if err := LeaveWishClaim(wish.ID, claimer.ID); err != nil {
			t.Fatalf("round %d: failed to leave the claim: %v", round, err)
		}
		if isOnClaim(t, wish.ID, claimer.ID) {
			t.Fatalf("round %d: expected the claimer to be off the claim", round)
		}
	}
	if err := LeaveWishClaim(wish.ID, claimer.ID); !errors.Is(err, ErrWishClaimNotFound) {
		t.Errorf("leaving with no claim err = %v, want ErrWishClaimNotFound", err)
	}
}

func TestCreateWishClaimInDBRefusesWhenNoUnitsAreLeft(t *testing.T) {
	setupTestDB(t)
	owner, first, second := createTestUser(t), createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Contested")

	if err := claimWish(wish.ID, first.ID, 1); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if err := claimWish(wish.ID, second.ID, 1); !errors.Is(err, ErrWishAlreadyClaimed) {
		t.Fatalf("second claim err = %v, want ErrWishAlreadyClaimed", err)
	}

	// Once released, the wish can be claimed again.
	if err := LeaveWishClaim(wish.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := claimWish(wish.ID, second.ID, 1); err != nil {
		t.Errorf("claim after release: %v", err)
	}
}

func TestCreateWishClaimInDBCountsUnits(t *testing.T) {
	setupTestDB(t)
	owner, first, second, third := createTestUser(t), createTestUser(t), createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Socks")
	setWishQuantity(t, wish.ID, 3)

	if err := claimWish(wish.ID, first.ID, 2); err != nil {
		t.Fatalf("claim of 2 of 3: %v", err)
	}
	if err := claimWish(wish.ID, first.ID, 1); !errors.Is(err, ErrAlreadyOnWishClaim) {
		t.Errorf("a second claim by the same user err = %v, want ErrAlreadyOnWishClaim", err)
	}
	if err := claimWish(wish.ID, second.ID, 2); !errors.Is(err, ErrWishAlreadyClaimed) {
		t.Errorf("claim of 2 with 1 left err = %v, want ErrWishAlreadyClaimed", err)
	}
	// A claim of no units takes one.
	if err := claimWish(wish.ID, second.ID, 0); err != nil {
		t.Fatalf("claim of the last unit: %v", err)
	}
	if err := claimWish(wish.ID, third.ID, 1); !errors.Is(err, ErrWishAlreadyClaimed) {
		t.Errorf("claim with none left err = %v, want ErrWishAlreadyClaimed", err)
	}

	claims, err := GetWishClaimFromWish(wish.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(claims) != 2 || claims[0].User.ID != first.ID || claims[0].Quantity != 2 || claims[1].User.ID != second.ID || claims[1].Quantity != 1 {
		t.Errorf("claims = %+v, want the first claimer's 2 units, then the second's 1", claims)
	}

	// A quantity lowered below what is claimed leaves nothing to claim.
	setWishQuantity(t, wish.ID, 1)
	if err := LeaveWishClaim(wish.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	if err := claimWish(wish.ID, third.ID, 1); !errors.Is(err, ErrWishAlreadyClaimed) {
		t.Errorf("claim on an over-claimed wish err = %v, want ErrWishAlreadyClaimed", err)
	}
}

func TestUnitsUnavailableErrorSaysHowManyAreLeft(t *testing.T) {
	setupTestDB(t)
	owner, first, second := createTestUser(t), createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Socks")
	setWishQuantity(t, wish.ID, 3)
	if err := claimWish(wish.ID, first.ID, 2); err != nil {
		t.Fatal(err)
	}

	err := claimWish(wish.ID, second.ID, 2)
	var unavailable *UnitsUnavailableError
	if !errors.As(err, &unavailable) || unavailable.Available != 1 || err.Error() != ErrWishAlreadyClaimed.Error() {
		t.Errorf("err = %v, want a UnitsUnavailableError with 1 available", err)
	}
}

func TestUpdateWishClaim(t *testing.T) {
	setupTestDB(t)
	owner, first, second, stranger := createTestUser(t), createTestUser(t), createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Socks")
	setWishQuantity(t, wish.ID, 4)
	if err := claimWish(wish.ID, first.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := claimWish(wish.ID, second.ID, 1); err != nil {
		t.Fatal(err)
	}
	units := func(userID uuid.UUID) int {
		t.Helper()
		claim, err := claimOfUser(Instance, wish.ID, userID)
		if err != nil || claim == nil {
			t.Fatalf("claim of %s = (%v, %v)", userID, claim, err)
		}
		return claim.Quantity
	}

	// Up to what the other claim leaves, and no further.
	if err := UpdateWishClaim(wish.ID, first.ID, intPtr(3), nil); err != nil {
		t.Fatalf("raise to 3 of 4: %v", err)
	}
	err := UpdateWishClaim(wish.ID, first.ID, intPtr(4), nil)
	var unavailable *UnitsUnavailableError
	if !errors.As(err, &unavailable) || unavailable.Available != 3 {
		t.Errorf("raise past what is left err = %v, want 3 available", err)
	}
	if got := units(first.ID); got != 3 {
		t.Errorf("units after a refused raise = %d, want 3", got)
	}

	// Lowering always works, even on a wish now over-claimed.
	setWishQuantity(t, wish.ID, 1)
	if err := UpdateWishClaim(wish.ID, first.ID, intPtr(2), nil); err != nil {
		t.Errorf("lowering an over-claimed claim: %v", err)
	}
	if got := units(first.ID); got != 2 {
		t.Errorf("units after lowering = %d, want 2", got)
	}

	if err := UpdateWishClaim(wish.ID, stranger.ID, intPtr(1), nil); !errors.Is(err, ErrWishClaimNotFound) {
		t.Errorf("change without a claim err = %v, want ErrWishClaimNotFound", err)
	}
	if err := UpdateWishClaim(uuid.New(), first.ID, intPtr(1), nil); !errors.Is(err, ErrWishClaimNotFound) {
		t.Errorf("change on a missing wish err = %v, want ErrWishClaimNotFound", err)
	}

	// Someone who joined a claim can't change it.
	claim, err := claimOfUser(Instance, wish.ID, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	joined := models.WishClaimParticipant{ClaimID: claim.ID, UserID: stranger.ID}
	joined.ID = uuid.New()
	if err := Instance.Create(&joined).Error; err != nil {
		t.Fatal(err)
	}
	if err := UpdateWishClaim(wish.ID, stranger.ID, intPtr(1), nil); !errors.Is(err, ErrNotWishClaimOrganizer) {
		t.Errorf("change by a participant err = %v, want ErrNotWishClaimOrganizer", err)
	}
}

func TestCreateWishClaimInDBUnknownWish(t *testing.T) {
	setupTestDB(t)
	claimer := createTestUser(t)
	if err := claimWish(uuid.New(), claimer.ID, 1); !errors.Is(err, ErrClaimedWishNotFound) {
		t.Errorf("claim of a missing wish err = %v, want ErrClaimedWishNotFound", err)
	}
}

// A claim of an account deleted before claims had participants holds no
// units, as it did when claims of disabled accounts counted as free.
func TestCreateWishClaimInDBIgnoresClaimsOfDisabledAccounts(t *testing.T) {
	setupTestDB(t)
	owner, gone, claimer := createTestUser(t), createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Orphaned")
	if err := claimWish(wish.ID, gone.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := Instance.Model(&models.User{}).Where("users.id = ?", gone.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}

	if claims, err := GetWishClaimFromWish(wish.ID); err != nil || len(claims) != 0 {
		t.Errorf("claims = (%v, %v), want none shown for a deleted account", claims, err)
	}
	if err := claimWish(wish.ID, claimer.ID, 1); err != nil {
		t.Errorf("the deleted account's wish can't be claimed: %v", err)
	}
}

// Many claimers at once on separate connections: the lock must let exactly
// as many through as there are units. A file database is used because the
// in-memory one in setupTestDB has a single connection, which would
// serialize the claims anyway.
func TestCreateWishClaimInDBConcurrentClaims(t *testing.T) {
	dbSQL, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "claims.db")+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatalf("failed to open sqlite: %v", err)
	}
	t.Cleanup(func() { dbSQL.Close() })
	instance, err := gorm.Open(sqlite.Dialector{Conn: dbSQL}, &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open gorm: %v", err)
	}
	if err := instance.AutoMigrate(allModels()...); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}
	previous := Instance
	Instance = instance
	t.Cleanup(func() { Instance = previous })

	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	for _, units := range []int{1, 3} {
		wish := createWishForOwner(t, wishlist.ID, owner.ID, "Wanted")
		setWishQuantity(t, wish.ID, units)
		claimers := make([]models.User, 8)
		for i := range claimers {
			claimers[i] = createTestUser(t)
		}

		var wg sync.WaitGroup
		results := make(chan error, len(claimers))
		for _, claimer := range claimers {
			wg.Go(func() { results <- claimWish(wish.ID, claimer.ID, 1) })
		}
		wg.Wait()
		close(results)

		succeeded := 0
		for err := range results {
			if err == nil {
				succeeded++
			} else if !errors.Is(err, ErrWishAlreadyClaimed) {
				t.Errorf("quantity %d: unexpected claim error: %v", units, err)
			}
		}
		if succeeded != units {
			t.Errorf("quantity %d: %d claims succeeded, want %d", units, succeeded, units)
		}
	}
}

func TestLeaveWishClaimHandsTheClaimOver(t *testing.T) {
	setupTestDB(t)
	owner, organizer, partner := createTestUser(t), createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Shared")
	claim := models.WishClaim{WishID: wish.ID, UserID: organizer.ID}
	claim.ID = uuid.New()
	if _, err := CreateWishClaimInDB(claim, nil); err != nil {
		t.Fatal(err)
	}
	joined := models.WishClaimParticipant{ClaimID: claim.ID, UserID: partner.ID}
	joined.ID = uuid.New()
	joined.CreatedAt = time.Now().Add(time.Minute)
	if err := Instance.Create(&joined).Error; err != nil {
		t.Fatal(err)
	}

	if err := LeaveWishClaim(wish.ID, organizer.ID); err != nil {
		t.Fatal(err)
	}
	claims, err := GetWishClaimFromWish(wish.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(claims) != 1 || claims[0].User.ID != partner.ID || len(claims[0].Participants) != 1 {
		t.Fatalf("claims = %+v, want the partner alone on the claim as its organizer", claims)
	}

	if err := LeaveWishClaim(wish.ID, partner.ID); err != nil {
		t.Fatal(err)
	}
	if claims, err := GetWishClaimFromWish(wish.ID); err != nil || len(claims) != 0 {
		t.Errorf("claims = (%v, %v), want none once the last participant left", claims, err)
	}
}

func TestJoinWishClaim(t *testing.T) {
	setupTestDB(t)
	owner, organizer, partner, other := createTestUser(t), createTestUser(t), createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Bicycle")
	setWishQuantity(t, wish.ID, 2)
	if err := claimWish(wish.ID, organizer.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := claimWish(wish.ID, other.ID, 1); err != nil {
		t.Fatal(err)
	}
	claims, err := GetWishClaimFromWish(wish.ID)
	if err != nil || len(claims) != 2 {
		t.Fatalf("claims = (%v, %v), want two", claims, err)
	}
	claimID := claims[0].ID
	if claims[0].User.ID != organizer.ID {
		claimID = claims[1].ID
	}

	if err := JoinWishClaim(wish.ID, claimID, partner.ID, nil); !errors.Is(err, ErrWishClaimNotOpen) {
		t.Fatalf("join a closed claim = %v, want ErrWishClaimNotOpen", err)
	}
	if err := UpdateWishClaim(wish.ID, organizer.ID, nil, boolPtr(true)); err != nil {
		t.Fatal(err)
	}
	if err := JoinWishClaim(wish.ID, uuid.New(), partner.ID, nil); !errors.Is(err, ErrJoinedClaimNotFound) {
		t.Errorf("join an unknown claim = %v, want ErrJoinedClaimNotFound", err)
	}
	if err := JoinWishClaim(uuid.New(), claimID, partner.ID, nil); !errors.Is(err, ErrJoinedClaimNotFound) {
		t.Errorf("join through an unknown wish = %v, want ErrJoinedClaimNotFound", err)
	}
	if err := JoinWishClaim(wish.ID, claimID, other.ID, nil); !errors.Is(err, ErrAlreadyOnWishClaim) {
		t.Errorf("join while on another claim = %v, want ErrAlreadyOnWishClaim", err)
	}

	// Both units are claimed; joining shares one rather than taking another.
	if err := JoinWishClaim(wish.ID, claimID, partner.ID, nil); err != nil {
		t.Fatalf("join = %v", err)
	}
	if left, err := unclaimedUnits(Instance, wish.ID); err != nil || left != 0 {
		t.Errorf("units left = (%d, %v), want 0", left, err)
	}
	if err := JoinWishClaim(wish.ID, claimID, partner.ID, nil); !errors.Is(err, ErrAlreadyOnWishClaim) {
		t.Errorf("join twice = %v, want ErrAlreadyOnWishClaim", err)
	}
	if err := UpdateWishClaim(wish.ID, partner.ID, nil, boolPtr(false)); !errors.Is(err, ErrNotWishClaimOrganizer) {
		t.Errorf("close by a participant = %v, want ErrNotWishClaimOrganizer", err)
	}

	// The partner, who joined later, takes over when the organizer leaves,
	// and the claim stays open.
	if err := Instance.Model(&models.WishClaimParticipant{}).Where("wish_claim_participants.user_id = ?", partner.ID).
		UpdateColumn("created_at", time.Now().Add(time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if err := LeaveWishClaim(wish.ID, organizer.ID); err != nil {
		t.Fatal(err)
	}
	claims, _ = GetWishClaimFromWish(wish.ID)
	for _, claim := range claims {
		if claim.ID == claimID && (claim.User.ID != partner.ID || !claim.OpenToJoin) {
			t.Errorf("claim after the organizer left = %+v, want the partner organizing it, still open", claim)
		}
	}

	// A released claim can't be joined.
	if err := LeaveWishClaim(wish.ID, partner.ID); err != nil {
		t.Fatal(err)
	}
	if err := JoinWishClaim(wish.ID, claimID, organizer.ID, nil); !errors.Is(err, ErrJoinedClaimNotFound) {
		t.Errorf("join a released claim = %v, want ErrJoinedClaimNotFound", err)
	}
}

func TestGetClaimedWishIDsOnWishlists(t *testing.T) {
	setupTestDB(t)
	owner, claimer := createTestUser(t), createTestUser(t)
	listA, listB := createTestWishlist(t, owner.ID), createTestWishlist(t, owner.ID)
	claimed := createWishForOwner(t, listA.ID, owner.ID, "Claimed")
	if err := AddWishToWishlist(claimed.ID, listB.ID, nil); err != nil {
		t.Fatal(err)
	}
	createWishForOwner(t, listA.ID, owner.ID, "Unclaimed")
	released := createWishForOwner(t, listA.ID, owner.ID, "Released")
	for _, wish := range []models.Wish{claimed, released} {
		if err := claimWish(wish.ID, claimer.ID, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := LeaveWishClaim(released.ID, claimer.ID); err != nil {
		t.Fatal(err)
	}

	wishIDs, err := GetClaimedWishIDsOnWishlists([]uuid.UUID{listA.ID, listB.ID})
	if err != nil || len(wishIDs) != 1 || wishIDs[0] != claimed.ID {
		t.Errorf("claimed wishes = (%v, %v), want only the claimed one, once", wishIDs, err)
	}
	if wishIDs, err := GetClaimedWishIDsOnWishlists(nil); err != nil || len(wishIDs) != 0 {
		t.Errorf("claimed wishes on no lists = (%v, %v), want none", wishIDs, err)
	}
}

func TestUpdateWishClaimWithNothingToChange(t *testing.T) {
	setupTestDB(t)
	owner, claimer := createTestUser(t), createTestUser(t)
	wish := createWishForOwner(t, createTestWishlist(t, owner.ID).ID, owner.ID, "Gift")
	if err := claimWish(wish.ID, claimer.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := UpdateWishClaim(wish.ID, claimer.ID, nil, nil); err != nil {
		t.Errorf("empty change = %v, want nil", err)
	}
}

func TestLeaveWishClaimsOfUser(t *testing.T) {
	setupTestDB(t)
	owner, claimer := createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	first := createWishForOwner(t, wishlist.ID, owner.ID, "Released")
	second := createWishForOwner(t, wishlist.ID, owner.ID, "Also released")
	for _, wish := range []models.Wish{first, second} {
		if err := claimWish(wish.ID, claimer.ID, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := LeaveWishClaimsOfUser(claimer.ID); err != nil {
		t.Fatal(err)
	}
	for _, wish := range []models.Wish{first, second} {
		if isOnClaim(t, wish.ID, claimer.ID) {
			t.Errorf("claim of %q still live", wish.Name)
		}
	}
}

// MigrateWishClaims takes a database an older version ran against: the
// one-claim index, claims nobody is on, a claim released the old way and one
// of a deleted account. Running it twice must be harmless.
func TestMigrateWishClaims(t *testing.T) {
	setupTestDB(t)
	if err := Instance.Exec("CREATE UNIQUE INDEX idx_wish_claims_one_live ON wish_claims (wish_id) WHERE enabled AND deleted_at IS NULL").Error; err != nil {
		t.Fatalf("failed to add the old index: %v", err)
	}
	owner, kept, gone := createTestUser(t), createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	held := createWishForOwner(t, wishlist.ID, owner.ID, "Held")
	dropped := createWishForOwner(t, wishlist.ID, owner.ID, "Dropped")
	orphaned := createWishForOwner(t, wishlist.ID, owner.ID, "Orphaned")

	// An older version writes claims without participants, and releases
	// them by clearing enabled; the state column's default makes them all
	// active.
	seed := func(wishID, userID uuid.UUID, enabled bool) uuid.UUID {
		t.Helper()
		claim := models.WishClaim{WishID: wishID, UserID: userID, Enabled: true}
		claim.ID = uuid.New()
		if err := Instance.Create(&claim).Error; err != nil {
			t.Fatalf("failed to seed claim: %v", err)
		}
		if !enabled {
			if err := Instance.Model(&claim).Update("enabled", false).Error; err != nil {
				t.Fatal(err)
			}
		}
		return claim.ID
	}
	heldID := seed(held.ID, kept.ID, true)
	droppedID := seed(dropped.ID, kept.ID, false)
	orphanedID := seed(orphaned.ID, gone.ID, true)
	if err := Instance.Model(&models.User{}).Where("users.id = ?", gone.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}

	for round := 1; round <= 2; round++ {
		if err := MigrateWishClaims(); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
	}

	if Instance.Migrator().HasIndex(&models.WishClaim{}, "idx_wish_claims_one_live") {
		t.Error("the one-claim index is still there")
	}
	for id, want := range map[uuid.UUID]string{heldID: models.WishClaimActive, droppedID: models.WishClaimReleased, orphanedID: models.WishClaimReleased} {
		var claim models.WishClaim
		if err := Instance.Where("wish_claims.id = ?", id).First(&claim).Error; err != nil {
			t.Fatal(err)
		}
		if claim.State != want || claim.Enabled != (want == models.WishClaimActive) {
			t.Errorf("claim %s state = %q, enabled = %v; want %q", id, claim.State, claim.Enabled, want)
		}
	}
	var participants []models.WishClaimParticipant
	if err := Instance.Find(&participants).Error; err != nil {
		t.Fatal(err)
	}
	if len(participants) != 1 || participants[0].ClaimID != heldID || participants[0].UserID != kept.ID {
		t.Errorf("participants = %+v, want only the claimer on the live claim", participants)
	}
	if claims, err := GetWishClaimFromWish(held.ID); err != nil || len(claims) != 1 || claims[0].User.ID != kept.ID {
		t.Errorf("claims of the held wish = (%+v, %v), want the claimer's", claims, err)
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
	if _, err := CreateWishClaimInDB(claim, nil); err == nil {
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
		"SetWishOwner": func() error {
			return SetWishOwner(uuid.New(), uuid.New(), uuid.New())
		},
		"SplitWishOffWishlist": func() error {
			_, err := SplitWishOffWishlist(uuid.New(), uuid.New(), uuid.New(), models.Wish{}, nil, nil)
			return err
		},
		"UserManagesAnyWishlistOfWish": func() error {
			_, err := UserManagesAnyWishlistOfWish(uuid.New(), uuid.New())
			return err
		},
		"LeaveWishClaim": func() error {
			return LeaveWishClaim(uuid.New(), uuid.New())
		},
		"LeaveWishClaimsOfUser": func() error {
			return LeaveWishClaimsOfUser(uuid.New())
		},
		"MigrateWishClaims": MigrateWishClaims,
		"CreateWishInDB": func() error {
			_, err := CreateWishInDB(models.Wish{})
			return err
		},
		"CreateWishClaimInDB": func() error {
			_, err := CreateWishClaimInDB(models.WishClaim{}, nil)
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
	if err := LeaveWishClaim(missing, uuid.New()); !errors.Is(err, ErrWishClaimNotFound) {
		t.Errorf("LeaveWishClaim = %v, want ErrWishClaimNotFound", err)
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
	if _, err := CreateWishClaimInDB(claim, nil); err != nil {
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
	owner := createTestUser(t)
	claimed := createWishForOwner(t, createTestWishlist(t, owner.ID).ID, owner.ID, "w")
	forceRowsAffected(t, "create", "wishes", 0)
	forceRowsAffected(t, "create", "wish_claims", 0)

	wish := models.Wish{Name: "w", Enabled: true, OwnerID: uuid.New(), WishlistID: uuid.New()}
	wish.ID = uuid.New()
	if _, err := CreateWishInDB(wish); err == nil || err.Error() != "Wish not added to database." {
		t.Errorf("CreateWishInDB error = %v, want \"Wish not added to database.\"", err)
	}
	claim := models.WishClaim{WishID: claimed.ID, UserID: uuid.New()}
	claim.ID = uuid.New()
	if _, err := CreateWishClaimInDB(claim, nil); err == nil || err.Error() != "WishClaim not added to database." {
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

// Each statement of the claim writes can fail; the write reports it and, being
// one transaction, leaves the claims as they were.
// claimFaultFixture is a wish, maybe claimed by claimer, and another user.
type claimFaultFixture struct {
	wish            models.Wish
	claimer, second models.User
}

// joinOnlyClaim has the second user join the claimer's claim, which the
// fixture opened. Looking the claim up first is one wish_claims query, so
// the join's own come after it.
func joinOnlyClaim(f claimFaultFixture) error {
	claims, err := GetWishClaimFromWish(f.wish.ID)
	if err != nil {
		return err
	} else if len(claims) != 1 {
		return errors.New("no claim to join")
	}
	return JoinWishClaim(f.wish.ID, claims[0].ID, f.second.ID, nil)
}

func TestWishClaimWritesReportFaults(t *testing.T) {
	type fixture = claimFaultFixture
	setup := func(t *testing.T, claimed bool) fixture {
		setupTestDB(t)
		owner := createTestUser(t)
		f := fixture{wish: createWishForOwner(t, createTestWishlist(t, owner.ID).ID, owner.ID, "Wanted"), claimer: createTestUser(t), second: createTestUser(t)}
		if claimed {
			if err := claimWish(f.wish.ID, f.claimer.ID, 1); err != nil {
				t.Fatal(err)
			}
			if err := UpdateWishClaim(f.wish.ID, f.claimer.ID, nil, boolPtr(true)); err != nil {
				t.Fatal(err)
			}
		}
		return f
	}
	cases := []struct {
		name    string
		claimed bool
		kind    string
		table   string
		skip    int
		call    func(f fixture) error
	}{
		{name: "claim: lock", kind: "update", table: "wishes", call: func(f fixture) error { return claimWish(f.wish.ID, f.second.ID, 1) }},
		{name: "claim: own claim", kind: "query", table: "wish_claims", call: func(f fixture) error { return claimWish(f.wish.ID, f.second.ID, 1) }},
		{name: "claim: quantity", kind: "query", table: "wishes", call: func(f fixture) error { return claimWish(f.wish.ID, f.second.ID, 1) }},
		{name: "claim: units", kind: "query", table: "wish_claims", skip: 1, call: func(f fixture) error { return claimWish(f.wish.ID, f.second.ID, 1) }},
		{name: "claim: participant", kind: "create", table: "wish_claim_participants", call: func(f fixture) error { return claimWish(f.wish.ID, f.second.ID, 1) }},
		{name: "change: lock", claimed: true, kind: "update", table: "wishes", call: func(f fixture) error { return UpdateWishClaim(f.wish.ID, f.claimer.ID, intPtr(2), nil) }},
		{name: "change: own claim", claimed: true, kind: "query", table: "wish_claims", call: func(f fixture) error { return UpdateWishClaim(f.wish.ID, f.claimer.ID, intPtr(2), nil) }},
		{name: "change: units left", claimed: true, kind: "query", table: "wishes", call: func(f fixture) error { return UpdateWishClaim(f.wish.ID, f.claimer.ID, intPtr(2), nil) }},
		// The same number skips the count and goes straight to saving.
		{name: "change: save", claimed: true, kind: "update", table: "wish_claims", call: func(f fixture) error { return UpdateWishClaim(f.wish.ID, f.claimer.ID, intPtr(1), nil) }},
		{name: "join: lock", claimed: true, kind: "update", table: "wishes", call: func(f fixture) error { return joinOnlyClaim(f) }},
		{name: "join: own claim", claimed: true, kind: "query", table: "wish_claims", skip: 1, call: func(f fixture) error { return joinOnlyClaim(f) }},
		{name: "join: the claim", claimed: true, kind: "query", table: "wish_claims", skip: 2, call: func(f fixture) error { return joinOnlyClaim(f) }},
		{name: "join: participant", claimed: true, kind: "create", table: "wish_claim_participants", call: func(f fixture) error { return joinOnlyClaim(f) }},
		{name: "read: participants", claimed: true, kind: "query", table: "wish_claim_participants", call: func(f fixture) error {
			_, err := GetWishClaimFromWish(f.wish.ID)
			return err
		}},
		{name: "leave: lock", claimed: true, kind: "update", table: "wishes", call: func(f fixture) error { return LeaveWishClaim(f.wish.ID, f.claimer.ID) }},
		{name: "leave: own claim", claimed: true, kind: "query", table: "wish_claims", call: func(f fixture) error { return LeaveWishClaim(f.wish.ID, f.claimer.ID) }},
		{name: "leave: remove", claimed: true, kind: "delete", table: "wish_claim_participants", call: func(f fixture) error { return LeaveWishClaim(f.wish.ID, f.claimer.ID) }},
		{name: "leave: who is left", claimed: true, kind: "query", table: "wish_claim_participants", call: func(f fixture) error { return LeaveWishClaim(f.wish.ID, f.claimer.ID) }},
		{name: "leave all: claims", claimed: true, kind: "query", table: "wish_claims", call: func(f fixture) error { return LeaveWishClaimsOfUser(f.claimer.ID) }},
		{name: "leave all: leave", claimed: true, kind: "update", table: "wishes", call: func(f fixture) error { return LeaveWishClaimsOfUser(f.claimer.ID) }},
		{name: "migrate: released", claimed: true, kind: "update", table: "wish_claims", call: func(f fixture) error { return MigrateWishClaims() }},
		{name: "migrate: unattended", claimed: true, kind: "query", table: "wish_claims", call: func(f fixture) error { return MigrateWishClaims() }},
		{name: "migrate: departed", claimed: true, kind: "query", table: "wish_claims", skip: 1, call: func(f fixture) error { return MigrateWishClaims() }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := setup(t, c.claimed)
			before := snapshotTables(t)
			injectFaultOnce(t, c.kind, c.table, c.skip)
			if err := c.call(f); !errors.Is(err, errInjected) {
				t.Errorf("err = %v, want the injected fault", err)
			}
			if after := snapshotTables(t); after != before {
				t.Errorf("a failed write changed the database:\nbefore %s\nafter  %s", before, after)
			}
		})
	}

	// Claims left behind by an older version get a participant, and that
	// insert can fail too.
	t.Run("migrate: backfill", func(t *testing.T) {
		f := setup(t, false)
		claim := models.WishClaim{WishID: f.wish.ID, UserID: f.claimer.ID, Enabled: true}
		claim.ID = uuid.New()
		if err := Instance.Create(&claim).Error; err != nil {
			t.Fatal(err)
		}
		injectFault(t, "create", "wish_claim_participants", 0)
		if err := MigrateWishClaims(); !errors.Is(err, errInjected) {
			t.Errorf("err = %v, want the injected fault", err)
		}
	})
	t.Run("migrate: departed leave", func(t *testing.T) {
		f := setup(t, true)
		if err := Instance.Model(&models.User{}).Where("users.id = ?", f.claimer.ID).Update("enabled", false).Error; err != nil {
			t.Fatal(err)
		}
		injectFault(t, "update", "wishes", 0)
		if err := MigrateWishClaims(); !errors.Is(err, errInjected) {
			t.Errorf("err = %v, want the injected fault", err)
		}
	})
}

// injectFaultOnce is injectFault for a single statement: the (skip+1)th of
// its kind against table fails and later ones run, so a test can read the
// table back afterwards.
func injectFaultOnce(t *testing.T, kind, table string, skip int) {
	t.Helper()
	seen := 0
	err := registerCallback(kind, false, func(db *gorm.DB) {
		if db.Statement.Table != table {
			return
		}
		seen++
		if seen == skip+1 {
			db.AddError(errInjected)
		}
	})
	if err != nil {
		t.Fatalf("failed to register fault callback: %v", err)
	}
}

func TestUserManagesAnyWishlistOfWish(t *testing.T) {
	setupTestDB(t)
	owner, collaborator, stranger, otherOwner := createTestUser(t), createTestUser(t), createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	shared := createTestWishlist(t, otherOwner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Managed")
	if err := AddWishToWishlist(wish.ID, shared.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err := CreateWishlistCollaboratorInDB(models.WishlistCollaborator{GormModel: models.GormModel{ID: uuid.New()}, WishlistID: shared.ID, UserID: collaborator.ID, Enabled: true}); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		name string
		user models.User
		want bool
	}{{"owner of one list", owner, true}, {"owner of the other list", otherOwner, true}, {"collaborator on one list", collaborator, true}, {"stranger", stranger, false}} {
		if got, err := UserManagesAnyWishlistOfWish(c.user.ID, wish.ID); err != nil || got != c.want {
			t.Errorf("%s: (%v, %v), want %v", c.name, got, err, c.want)
		}
	}

	// A deleted wishlist doesn't count.
	if err := DeleteWishlist(shared.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := UserManagesAnyWishlistOfWish(collaborator.ID, wish.ID); err != nil || got {
		t.Errorf("collaborator on a deleted list: (%v, %v), want false", got, err)
	}
}

// A batch that mixes categorized and uncategorized wishes made GORM write the
// uncategorized rows' category as DEFAULT, which SQLite refuses inside a
// multi-row VALUES list, so upgrading a SQLite install with both kinds of
// wishes failed at startup.
func TestEnsureWishPlacementsMixedCategories(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	mixedList := createTestWishlist(t, owner.ID)
	plainList := createTestWishlist(t, owner.ID)
	otherList := createTestWishlist(t, owner.ID)
	categoryID := uuid.New()

	// Stored the way an older version stored wishes: no placement.
	legacyWish := func(name string, wishlistID uuid.UUID, categoryID *uuid.UUID) models.Wish {
		t.Helper()
		wish := models.Wish{Name: name, Enabled: true, OwnerID: owner.ID, WishlistID: wishlistID, CategoryID: categoryID}
		wish.ID = uuid.New()
		if err := Instance.Create(&wish).Error; err != nil {
			t.Fatalf("failed to create legacy wish %q: %v", name, err)
		}
		return wish
	}
	categorized := legacyWish("Categorized", mixedList.ID, &categoryID)
	uncategorized := legacyWish("Uncategorized", mixedList.ID, nil)
	plain := legacyWish("Plain", plainList.ID, nil)

	// A wish that is already placed and also shown on a second wishlist.
	shared := createWishForOwner(t, mixedList.ID, owner.ID, "Shared")
	extra := models.WishlistWish{WishlistID: otherList.ID, WishID: shared.ID, CategoryID: &categoryID}
	extra.ID = uuid.New()
	if err := Instance.Create(&extra).Error; err != nil {
		t.Fatalf("failed to place the wish on a second wishlist: %v", err)
	}

	want := []struct {
		wish       models.Wish
		wishlistID uuid.UUID
		categoryID *uuid.UUID
	}{
		{categorized, mixedList.ID, &categoryID},
		{uncategorized, mixedList.ID, nil},
		{plain, plainList.ID, nil},
		{shared, mixedList.ID, nil},
		{shared, otherList.ID, &categoryID},
	}

	for run := 1; run <= 3; run++ {
		if err := EnsureWishPlacements(); err != nil {
			t.Fatalf("run %d: EnsureWishPlacements error: %v", run, err)
		}

		var total int64
		if err := Instance.Model(&models.WishlistWish{}).Count(&total).Error; err != nil {
			t.Fatalf("run %d: failed to count placements: %v", run, err)
		}
		if total != int64(len(want)) {
			t.Errorf("run %d: %d placements, want %d", run, total, len(want))
		}

		for _, w := range want {
			var placements []models.WishlistWish
			if err := Instance.Where("wishlist_wishes.wish_id = ? AND wishlist_wishes.wishlist_id = ?", w.wish.ID, w.wishlistID).Find(&placements).Error; err != nil {
				t.Fatalf("run %d: failed to read placements: %v", run, err)
			}
			if len(placements) != 1 {
				t.Errorf("run %d: %q has %d placements on %v, want 1", run, w.wish.Name, len(placements), w.wishlistID)
				continue
			}
			got := placements[0].CategoryID
			if (got == nil) != (w.categoryID == nil) || (got != nil && *got != *w.categoryID) {
				t.Errorf("run %d: %q on %v has category %v, want %v", run, w.wish.Name, w.wishlistID, got, w.categoryID)
			}
		}
	}

	if _, wishes, err := GetWishesFromWishlist(mixedList.ID); err != nil || len(wishes) != 3 {
		t.Errorf("GetWishesFromWishlist(mixed) = (%d wishes, %v), want 3", len(wishes), err)
	}
	if _, wishes, err := GetWishesFromWishlist(otherList.ID); err != nil || len(wishes) != 1 {
		t.Errorf("GetWishesFromWishlist(other) = (%d wishes, %v), want the shared wish", len(wishes), err)
	}
}

func TestSetWishOwner(t *testing.T) {
	setupTestDB(t)
	// former added the wish to listOwner's list, and collaborates no more.
	former := createTestUser(t)
	listOwner := createTestUser(t)
	wishlist := createTestWishlist(t, listOwner.ID)
	wish := createWishForOwner(t, wishlist.ID, former.ID, "Handed over")

	if err := SetWishOwner(wish.ID, former.ID, listOwner.ID); err != nil {
		t.Fatalf("SetWishOwner: %v", err)
	}
	stored, err := GetWishByWishID(wish.ID)
	if err != nil || stored == nil {
		t.Fatalf("GetWishByWishID = %v, %v", stored, err)
	}
	if stored.OwnerID != listOwner.ID {
		t.Errorf("owner = %v, want %v", stored.OwnerID, listOwner.ID)
	}

	if err := SetWishOwner(uuid.New(), former.ID, listOwner.ID); !errors.Is(err, ErrWishNotFound) {
		t.Errorf("SetWishOwner on an unknown wish = %v, want ErrWishNotFound", err)
	}

	// The owner changed since the caller read it: nothing happens.
	third := createTestUser(t)
	if err := SetWishOwner(wish.ID, former.ID, third.ID); !errors.Is(err, ErrWishNotFound) {
		t.Errorf("SetWishOwner from a former owner = %v, want ErrWishNotFound", err)
	}
	if stored, err := GetWishByWishID(wish.ID); err != nil || stored == nil || stored.OwnerID != listOwner.ID {
		t.Errorf("wish = %+v (%v), want it still %v's", stored, err, listOwner.ID)
	}
}

// A former owner who has come to manage one of the wish's lists again keeps
// it: the check is part of the update.
func TestSetWishOwnerFormerOwnerManagesAgain(t *testing.T) {
	cases := map[string]func(t *testing.T, former models.User, wishlist models.Wishlist, wish models.Wish){
		"collaborates again": func(t *testing.T, former models.User, wishlist models.Wishlist, wish models.Wish) {
			if err := CreateWishlistCollaboratorInDB(models.WishlistCollaborator{GormModel: models.GormModel{ID: uuid.New()}, WishlistID: wishlist.ID, UserID: former.ID, Enabled: true}); err != nil {
				t.Fatalf("CreateWishlistCollaboratorInDB: %v", err)
			}
		},
		"owns another of its lists": func(t *testing.T, former models.User, wishlist models.Wishlist, wish models.Wish) {
			own := createTestWishlist(t, former.ID)
			if err := AddWishToWishlist(wish.ID, own.ID, nil); err != nil {
				t.Fatalf("AddWishToWishlist: %v", err)
			}
		},
	}
	for name, prepare := range cases {
		t.Run(name, func(t *testing.T) {
			setupTestDB(t)
			former := createTestUser(t)
			listOwner := createTestUser(t)
			wishlist := createTestWishlist(t, listOwner.ID)
			wish := createWishForOwner(t, wishlist.ID, former.ID, "Kept")
			prepare(t, former, wishlist, wish)

			if err := SetWishOwner(wish.ID, former.ID, listOwner.ID); !errors.Is(err, ErrWishNotFound) {
				t.Errorf("SetWishOwner = %v, want ErrWishNotFound", err)
			}
			if stored, err := GetWishByWishID(wish.ID); err != nil || stored == nil || stored.OwnerID != former.ID {
				t.Errorf("wish = %+v (%v), want it still the former owner's", stored, err)
			}
		})
	}
}

// splitFixture is a wish of owner's on their list kept and on list, in
// category there, with two claims: moved and stayed.
func splitFixture(t *testing.T) (wish models.Wish, list models.Wishlist, kept models.Wishlist, category models.WishCategory, moved uuid.UUID, stayed uuid.UUID) {
	t.Helper()
	owner := createTestUser(t)
	listOwner := createTestUser(t)
	kept = createTestWishlist(t, owner.ID)
	list = createTestWishlist(t, listOwner.ID)
	category = createTestCategory(t, list.ID, "Books", 0)
	wish = createWishForOwner(t, kept.ID, owner.ID, "Split")
	if err := AddWishToWishlist(wish.ID, list.ID, &category.ID); err != nil {
		t.Fatalf("AddWishToWishlist: %v", err)
	}
	setWishQuantity(t, wish.ID, 2)
	for _, id := range []*uuid.UUID{&moved, &stayed} {
		claim := models.WishClaim{WishID: wish.ID, UserID: createTestUser(t).ID, Quantity: 1}
		claim.ID = uuid.New()
		if _, err := CreateWishClaimInDB(claim, nil); err != nil {
			t.Fatalf("CreateWishClaimInDB: %v", err)
		}
		*id = claim.ID
	}
	return
}

func claimWishID(t *testing.T, claimID uuid.UUID) uuid.UUID {
	t.Helper()
	var claim models.WishClaim
	if err := Instance.Where("id = ?", claimID).First(&claim).Error; err != nil {
		t.Fatalf("failed to read claim: %v", err)
	}
	return claim.WishID
}

func TestSplitWishOffWishlist(t *testing.T) {
	setupTestDB(t)
	wish, list, kept, category, moved, stayed := splitFixture(t)
	newOwner := list.OwnerID

	split := models.Wish{Name: wish.Name, Enabled: true, OwnerID: newOwner, Quantity: 1}
	split.ID = uuid.New()
	split.CreatedAt = wish.CreatedAt
	split, err := SplitWishOffWishlist(wish.ID, wish.OwnerID, list.ID, split, []uuid.UUID{moved}, nil)
	if err != nil {
		t.Fatalf("SplitWishOffWishlist: %v", err)
	}

	onList, err := GetWishOnWishlist(split.ID, list.ID)
	if err != nil || onList == nil {
		t.Fatalf("the copy isn't on the list: %v, %v", onList, err)
	}
	if onList.CategoryID == nil || *onList.CategoryID != category.ID {
		t.Errorf("copy's category = %v, want %v", onList.CategoryID, category.ID)
	}
	if onList.OwnerID != newOwner || !onList.CreatedAt.Equal(wish.CreatedAt) {
		t.Errorf("copy = owner %v created %v, want %v created %v", onList.OwnerID, onList.CreatedAt, newOwner, wish.CreatedAt)
	}

	if original, err := GetWishOnWishlist(wish.ID, list.ID); err != nil || original != nil {
		t.Errorf("the original is still on the list: %v, %v", original, err)
	}
	if original, err := GetWishOnWishlist(wish.ID, kept.ID); err != nil || original == nil {
		t.Errorf("the original left its other list: %v, %v", original, err)
	}
	stored, err := GetWishByWishID(wish.ID)
	if err != nil || stored == nil || stored.WishlistID != kept.ID {
		t.Errorf("original's mirrored list = %v (%v), want %v", stored, err, kept.ID)
	}

	if got := claimWishID(t, moved); got != split.ID {
		t.Errorf("moved claim is on %v, want the copy %v", got, split.ID)
	}
	if got := claimWishID(t, stayed); got != wish.ID {
		t.Errorf("other claim is on %v, want the original %v", got, wish.ID)
	}
}

// A wish deleted, or handed to someone else, since the caller checked it
// isn't split.
func TestSplitWishOffWishlistWishChanged(t *testing.T) {
	cases := map[string]func(t *testing.T, wish models.Wish) uuid.UUID{
		"deleted": func(t *testing.T, wish models.Wish) uuid.UUID {
			if err := Instance.Model(&models.Wish{}).Where("id = ?", wish.ID).Update("enabled", false).Error; err != nil {
				t.Fatal(err)
			}
			return wish.OwnerID
		},
		"another owner": func(t *testing.T, wish models.Wish) uuid.UUID {
			return uuid.New()
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			setupTestDB(t)
			wish, list, _, _, moved, _ := splitFixture(t)
			formerOwner := change(t, wish)
			split := models.Wish{Name: "Copy", Enabled: true, OwnerID: list.OwnerID}
			split.ID = uuid.New()
			if _, err := SplitWishOffWishlist(wish.ID, formerOwner, list.ID, split, []uuid.UUID{moved}, nil); !errors.Is(err, ErrWishNotFound) {
				t.Fatalf("err = %v, want ErrWishNotFound", err)
			}
			if got := claimWishID(t, moved); got != wish.ID {
				t.Errorf("claim moved to %v", got)
			}
			var copies int64
			if err := Instance.Model(&models.Wish{}).Where("id = ?", split.ID).Count(&copies).Error; err != nil || copies != 0 {
				t.Errorf("copies = %d (%v), want none", copies, err)
			}
		})
	}
}

func TestSplitWishOffWishlistNotOnList(t *testing.T) {
	setupTestDB(t)
	wish, _, _, _, _, _ := splitFixture(t)
	split := models.Wish{Name: "Copy", Enabled: true}
	split.ID = uuid.New()
	if _, err := SplitWishOffWishlist(wish.ID, wish.OwnerID, uuid.New(), split, nil, nil); !errors.Is(err, ErrWishNotOnWishlist) {
		t.Errorf("err = %v, want ErrWishNotOnWishlist", err)
	}
}

// Each step failing rolls the whole split back.
func TestSplitWishOffWishlistFailures(t *testing.T) {
	cases := []struct {
		name, kind, table string
		skip              int
	}{
		{"lock claims", "update", "wishes", 0},
		{"re-read the wish", "query", "wishes", 0},
		{"read placement", "query", "wishlist_wishes", 0},
		{"create copy", "create", "wishes", 0},
		{"place copy", "create", "wishlist_wishes", 0},
		{"remove placement", "delete", "wishlist_wishes", 0},
		{"read first placement", "query", "wishlist_wishes", 1},
		{"mirror", "update", "wishes", 1},
		{"move claims", "update", "wish_claims", 0},
		{"read shared claim", "query", "wish_claims", 0},
		{"read its people", "query", "wish_claim_participants", 0},
		{"create the share's claim", "create", "wish_claims", 0},
		{"leave the claim", "delete", "wish_claim_participants", 0},
		{"join the share's claim", "create", "wish_claim_participants", 0},
		{"hand the claim over", "update", "wish_claims", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupTestDB(t)
			wish, list, _, _, moved, stayed := splitFixture(t)
			// stayed is organized by someone who follows the copy, with
			// someone who doesn't.
			organizer := claimOrganizer(t, stayed)
			joinTestClaim(t, wish.ID, stayed, createTestUser(t).ID)
			split := models.Wish{Name: "Copy", Enabled: true, OwnerID: list.OwnerID}
			split.ID = uuid.New()
			injectFaultOnce(t, tc.kind, tc.table, tc.skip)
			shares := []ClaimShare{{ClaimID: stayed, UserIDs: []uuid.UUID{organizer}}}
			if _, err := SplitWishOffWishlist(wish.ID, wish.OwnerID, list.ID, split, []uuid.UUID{moved}, shares); err == nil {
				t.Fatal("SplitWishOffWishlist succeeded despite the fault")
			}
			if original, err := GetWishOnWishlist(wish.ID, list.ID); err != nil || original == nil {
				t.Errorf("the original left the list: %v, %v", original, err)
			}
			if got := claimWishID(t, moved); got != wish.ID {
				t.Errorf("claim moved to %v despite the failure", got)
			}
			if got := claimPeople(t, stayed); len(got) != 2 || got[0] != organizer || claimOrganizer(t, stayed) != organizer {
				t.Errorf("shared claim's people = %v, organizer %v; want it unchanged", got, claimOrganizer(t, stayed))
			}
		})
	}
}

func claimOrganizer(t *testing.T, claimID uuid.UUID) uuid.UUID {
	t.Helper()
	var claim models.WishClaim
	if err := Instance.Where("id = ?", claimID).First(&claim).Error; err != nil {
		t.Fatalf("failed to read claim: %v", err)
	}
	return claim.UserID
}

// claimPeople returns who is on a claim, longest-standing first.
func claimPeople(t *testing.T, claimID uuid.UUID) []uuid.UUID {
	t.Helper()
	var people []models.WishClaimParticipant
	if err := Instance.Where("claim_id = ?", claimID).Order("created_at, id").Find(&people).Error; err != nil {
		t.Fatalf("failed to read participants: %v", err)
	}
	ids := []uuid.UUID{}
	for _, person := range people {
		ids = append(ids, person.UserID)
	}
	return ids
}

// joinTestClaim opens a claim to others and puts userID on it.
func joinTestClaim(t *testing.T, wishID uuid.UUID, claimID uuid.UUID, userID uuid.UUID) {
	t.Helper()
	if err := Instance.Model(&models.WishClaim{}).Where("id = ?", claimID).Update("open_to_join", true).Error; err != nil {
		t.Fatalf("failed to open the claim: %v", err)
	}
	if err := JoinWishClaim(wishID, claimID, userID, nil); err != nil {
		t.Fatalf("JoinWishClaim: %v", err)
	}
}

// Some of a shared claim's people follow the copy onto a claim of their own,
// with the same units and openness; the others stay on the original.
func TestSplitWishOffWishlistShares(t *testing.T) {
	cases := []struct {
		name string
		// follow picks who follows the copy out of the organizer and the two
		// who joined, in that order.
		follow        func(people []uuid.UUID) []uuid.UUID
		wantOrganizer func(people []uuid.UUID) (onCopy uuid.UUID, onOriginal uuid.UUID)
	}{
		{"organizer and one joiner follow",
			func(p []uuid.UUID) []uuid.UUID { return []uuid.UUID{p[2], p[0]} },
			func(p []uuid.UUID) (uuid.UUID, uuid.UUID) { return p[0], p[1] }},
		{"a joiner follows",
			func(p []uuid.UUID) []uuid.UUID { return []uuid.UUID{p[2]} },
			func(p []uuid.UUID) (uuid.UUID, uuid.UUID) { return p[2], p[0] }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupTestDB(t)
			wish, list, _, _, _, stayed := splitFixture(t)
			setWishQuantity(t, wish.ID, 3)
			if err := Instance.Model(&models.WishClaim{}).Where("id = ?", stayed).Update("quantity", 2).Error; err != nil {
				t.Fatal(err)
			}
			people := []uuid.UUID{claimOrganizer(t, stayed)}
			for i := 0; i < 2; i++ {
				joiner := createTestUser(t).ID
				joinTestClaim(t, wish.ID, stayed, joiner)
				people = append(people, joiner)
			}
			following := tc.follow(people)
			wantCopyOrganizer, wantOriginalOrganizer := tc.wantOrganizer(people)

			split := models.Wish{Name: "Copy", Enabled: true, OwnerID: list.OwnerID, Quantity: 3}
			split.ID = uuid.New()
			split, err := SplitWishOffWishlist(wish.ID, wish.OwnerID, list.ID, split, nil, []ClaimShare{{ClaimID: stayed, UserIDs: following}})
			if err != nil {
				t.Fatalf("SplitWishOffWishlist: %v", err)
			}

			var onCopy []models.WishClaim
			if err := Instance.Where("wish_id = ?", split.ID).Find(&onCopy).Error; err != nil || len(onCopy) != 1 {
				t.Fatalf("claims on the copy = %+v (%v), want one", onCopy, err)
			}
			claim := onCopy[0]
			if claim.Quantity != 2 || !claim.OpenToJoin || claim.State != models.WishClaimActive || !claim.Enabled {
				t.Errorf("copy's claim = %+v, want 2 units, open and active", claim)
			}
			if claim.UserID != wantCopyOrganizer {
				t.Errorf("copy's claim organizer = %v, want %v", claim.UserID, wantCopyOrganizer)
			}
			followers := map[uuid.UUID]bool{}
			for _, id := range following {
				followers[id] = true
			}
			got := claimPeople(t, claim.ID)
			if len(got) != len(following) {
				t.Errorf("copy's claim people = %v, want %v", got, following)
			}
			for _, id := range got {
				if !followers[id] {
					t.Errorf("%v is on the copy's claim but didn't follow it", id)
				}
			}
			left := claimPeople(t, stayed)
			if len(left) != len(people)-len(following) {
				t.Errorf("original claim people = %v, want the %d who didn't follow", left, len(people)-len(following))
			}
			for _, id := range left {
				if followers[id] {
					t.Errorf("%v is still on the original claim", id)
				}
			}
			if got := claimOrganizer(t, stayed); got != wantOriginalOrganizer {
				t.Errorf("original claim organizer = %v, want %v", got, wantOriginalOrganizer)
			}
			if got := claimWishID(t, stayed); got != wish.ID {
				t.Errorf("original claim is on %v, want the original wish", got)
			}
		})
	}
}

// A share whose other people have all left since takes the whole claim, and
// one whose people have all left changes nothing.
func TestSplitWishOffWishlistSharesChangedMeanwhile(t *testing.T) {
	setupTestDB(t)
	wish, list, _, _, moved, stayed := splitFixture(t)
	organizer := claimOrganizer(t, stayed)
	split := models.Wish{Name: "Copy", Enabled: true, OwnerID: list.OwnerID, Quantity: 2}
	split.ID = uuid.New()
	shares := []ClaimShare{
		{ClaimID: stayed, UserIDs: []uuid.UUID{organizer}},
		{ClaimID: moved, UserIDs: []uuid.UUID{uuid.New()}},
	}
	split, err := SplitWishOffWishlist(wish.ID, wish.OwnerID, list.ID, split, nil, shares)
	if err != nil {
		t.Fatalf("SplitWishOffWishlist: %v", err)
	}
	if got := claimWishID(t, stayed); got != split.ID {
		t.Errorf("claim whose only person follows is on %v, want the copy", got)
	}
	if got := claimWishID(t, moved); got != wish.ID {
		t.Errorf("claim nobody on follows is on %v, want the original", got)
	}
}
