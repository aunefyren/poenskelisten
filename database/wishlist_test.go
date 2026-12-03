package database

import (
	"errors"
	"testing"
	"time"

	"aunefyren/poenskelisten/models"
	"aunefyren/poenskelisten/utilities"

	"github.com/google/uuid"
)

func TestCreateAndGetWishlist(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	found, got, err := GetWishlistByWishlistID(wishlist.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !found || got.ID != wishlist.ID {
		t.Fatalf("expected to find created wishlist")
	}

	// GetWishlist errors when not found.
	if _, err := GetWishlist(uuid.New()); err == nil {
		t.Fatalf("expected error for missing wishlist, got nil")
	}

	ownerID, err := GetWishlistOwner(wishlist.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ownerID != owner.ID {
		t.Fatalf("expected owner %v, got %v", owner.ID, ownerID)
	}
}

func TestGetOwnedWishlistsAndOwnership(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	stranger := createTestUser(t)
	createTestWishlist(t, owner.ID)
	wl := createTestWishlist(t, owner.ID)

	owned, err := GetOwnedWishlists(owner.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(owned) != 2 {
		t.Fatalf("expected 2 owned wishlists, got %d", len(owned))
	}

	if ok, err := VerifyUserOwnershipToWishlist(owner.ID, wl.ID); err != nil || !ok {
		t.Fatalf("expected owner to own wishlist (ok=%v err=%v)", ok, err)
	}
	if ok, err := VerifyUserOwnershipToWishlist(stranger.ID, wl.ID); err != nil || ok {
		t.Fatalf("expected stranger not to own wishlist (ok=%v err=%v)", ok, err)
	}
}

func TestVerifyUniqueWishlistNameForUser(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	wl := createTestWishlist(t, owner.ID)

	if unique, err := VerifyUniqueWishlistNameForUser("Totally new", owner.ID); err != nil || !unique {
		t.Fatalf("expected new name to be unique (unique=%v err=%v)", unique, err)
	}
	if unique, err := VerifyUniqueWishlistNameForUser(wl.Name, owner.ID); err != nil || unique {
		t.Fatalf("expected existing name to be reported taken (unique=%v err=%v)", unique, err)
	}
}

func TestGetPublicWishlistByHash(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	hash := uuid.New()

	now := time.Now()
	wishlist := models.Wishlist{
		Name:       "Public list",
		Enabled:    true,
		OwnerID:    owner.ID,
		Date:       &now,
		Public:     &utilities.DBTrue,
		PublicHash: hash,
	}
	wishlist.ID = uuid.New()
	if _, err := CreateWishlistInDB(wishlist); err != nil {
		t.Fatalf("failed to create public wishlist: %v", err)
	}

	found, got, err := GetPublicWishListByWishlistHash(hash)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !found || got.ID != wishlist.ID {
		t.Fatalf("expected to find public wishlist by hash")
	}

	// An unknown hash must not resolve.
	if found, _, err := GetPublicWishListByWishlistHash(uuid.New()); err != nil || found {
		t.Fatalf("expected unknown hash to not resolve (found=%v err=%v)", found, err)
	}
}

func TestDeleteWishlistSoftDisables(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	if err := DeleteWishlist(wishlist.ID); err != nil {
		t.Fatalf("DeleteWishlist returned error: %v", err)
	}

	found, _, err := GetWishlistByWishlistID(wishlist.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if found {
		t.Fatalf("expected disabled wishlist to be unreachable")
	}
}

func TestUpdateWishlistInDB(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	wishlist.Name = "Renamed list"
	wishlist.Description = "Updated"
	if _, err := UpdateWishlistInDB(wishlist); err != nil {
		t.Fatalf("UpdateWishlistInDB returned error: %v", err)
	}

	got, err := GetWishlist(wishlist.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Name != "Renamed list" || got.Description != "Updated" {
		t.Fatalf("wishlist not updated, got name=%q desc=%q", got.Name, got.Description)
	}
}

func TestVerifyUniqueWishNameInWishlist(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	createWishForOwner(t, wishlist.ID, owner.ID, "Existing wish")

	if unique, err := VerifyUniqueWishNameInWishlist("Brand new", wishlist.ID); err != nil || !unique {
		t.Fatalf("expected new wish name to be unique (unique=%v err=%v)", unique, err)
	}
	if unique, err := VerifyUniqueWishNameInWishlist("Existing wish", wishlist.ID); err != nil || unique {
		t.Fatalf("expected existing wish name to be taken (unique=%v err=%v)", unique, err)
	}
}

func TestWishlistMembershipChain(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	member := createTestUser(t)
	stranger := createTestUser(t)

	group := createTestGroup(t, owner.ID)
	addGroupMember(t, group.ID, member.ID)
	wishlist := createTestWishlist(t, owner.ID)
	membership := addWishlistMembership(t, wishlist.ID, group.ID)

	// Look up the membership row that links the group to the wishlist.
	found, gotMembership, err := GetMembershipIDForGroupToWishlist(wishlist.ID, group.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !found || gotMembership.ID != membership.ID {
		t.Fatalf("expected to find wishlist membership %v", membership.ID)
	}

	// Wishlists reachable by the member via the group.
	wishlists, err := GetWishlistsByUserIDThroughWishlistMemberships(member.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(wishlists) != 1 || wishlists[0].ID != wishlist.ID {
		t.Fatalf("expected member to reach 1 wishlist, got %d", len(wishlists))
	}

	// A stranger reaches nothing.
	none, err := GetWishlistsByUserIDThroughWishlistMemberships(stranger.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("expected stranger to reach 0 wishlists, got %d", len(none))
	}

	// Wishlists attached to the group.
	fromGroup, err := GetWishlistsFromGroup(group.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(fromGroup) != 1 || fromGroup[0].ID != wishlist.ID {
		t.Fatalf("expected 1 wishlist from group, got %d", len(fromGroup))
	}

	// Membership-based access check.
	if ok, err := VerifyUserMembershipToGroupMembershipToWishlist(member.ID, wishlist.ID); err != nil || !ok {
		t.Fatalf("expected member to have access via group (ok=%v err=%v)", ok, err)
	}
	if ok, err := VerifyUserMembershipToGroupMembershipToWishlist(stranger.ID, wishlist.ID); err != nil || ok {
		t.Fatalf("expected stranger to lack access (ok=%v err=%v)", ok, err)
	}

	// Deleting the wishlist membership severs the chain.
	if err := DeleteWishlistMembership(membership.ID); err != nil {
		t.Fatalf("DeleteWishlistMembership returned error: %v", err)
	}
	after, err := GetWishlistsByUserIDThroughWishlistMemberships(member.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(after) != 0 {
		t.Fatalf("expected 0 wishlists after membership delete, got %d", len(after))
	}
}

func TestGetWishlistsByUserIDThroughCollaborations(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	collab := models.WishlistCollaborator{
		UserID:     collaborator.ID,
		WishlistID: wishlist.ID,
		Enabled:    true,
	}
	collab.ID = uuid.New()
	if err := CreateWishlistCollaboratorInDB(collab); err != nil {
		t.Fatalf("failed to create collaborator: %v", err)
	}

	wishlists, err := GetWishlistsByUserIDThroughWishlistCollaborations(collaborator.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(wishlists) != 1 || wishlists[0].ID != wishlist.ID {
		t.Fatalf("expected collaborator to reach 1 wishlist, got %d", len(wishlists))
	}

	// Direct collaborator lookup by user + wishlist.
	got, err := GetWishlistCollaboratorByUserIDAndWishlistID(wishlist.ID, collaborator.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != collab.ID {
		t.Fatalf("expected collaborator %v, got %v", collab.ID, got.ID)
	}
}

func TestWishlistCollaborators(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	collab := models.WishlistCollaborator{
		UserID:     collaborator.ID,
		WishlistID: wishlist.ID,
		Enabled:    true,
	}
	collab.ID = uuid.New()
	if err := CreateWishlistCollaboratorInDB(collab); err != nil {
		t.Fatalf("failed to create collaborator: %v", err)
	}

	if ok, err := VerifyWishlistCollaboratorToWishlist(wishlist.ID, collaborator.ID); err != nil || !ok {
		t.Fatalf("expected collaborator to be verified (ok=%v err=%v)", ok, err)
	}

	collaborators, err := GetWishlistCollaboratorsFromWishlist(wishlist.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(collaborators) != 1 {
		t.Fatalf("expected 1 collaborator, got %d", len(collaborators))
	}

	if err := DeleteWishlistCollaboratorByWishlistCollaboratorID(collab.ID); err != nil {
		t.Fatalf("failed to delete collaborator: %v", err)
	}
	if ok, err := VerifyWishlistCollaboratorToWishlist(wishlist.ID, collaborator.ID); err != nil || ok {
		t.Fatalf("expected collaborator to be gone after delete (ok=%v err=%v)", ok, err)
	}
}

// A wishlist its owner has deleted is no longer shared with the members of
// its groups, even though the group and wishlist memberships stay enabled.
func TestVerifyUserMembershipToGroupMembershipToWishlist_DisabledWishlist(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	member := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addGroupMember(t, group.ID, member.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)

	if ok, err := VerifyUserMembershipToGroupMembershipToWishlist(member.ID, wishlist.ID); err != nil || !ok {
		t.Fatalf("expected member to have access on enabled wishlist (ok=%v err=%v)", ok, err)
	}

	if err := DeleteWishlist(wishlist.ID); err != nil {
		t.Fatalf("failed to delete wishlist: %v", err)
	}

	if ok, err := VerifyUserMembershipToGroupMembershipToWishlist(member.ID, wishlist.ID); err != nil || ok {
		t.Fatalf("expected membership verification to fail on deleted wishlist (ok=%v err=%v)", ok, err)
	}
}

func TestVerifyWishlistCollaboratorToWishlist_DisabledWishlist(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	collab := models.WishlistCollaborator{
		UserID:     collaborator.ID,
		WishlistID: wishlist.ID,
		Enabled:    true,
	}
	collab.ID = uuid.New()
	if err := CreateWishlistCollaboratorInDB(collab); err != nil {
		t.Fatalf("failed to create collaborator: %v", err)
	}

	if ok, err := VerifyWishlistCollaboratorToWishlist(wishlist.ID, collaborator.ID); err != nil || !ok {
		t.Fatalf("expected collaborator to be verified on enabled wishlist (ok=%v err=%v)", ok, err)
	}

	if err := DeleteWishlist(wishlist.ID); err != nil {
		t.Fatalf("failed to delete wishlist: %v", err)
	}

	if ok, err := VerifyWishlistCollaboratorToWishlist(wishlist.ID, collaborator.ID); err != nil || ok {
		t.Fatalf("expected collaborator verification to fail on deleted wishlist (ok=%v err=%v)", ok, err)
	}
}

func TestVerifyUniqueWishNameInWishlistExcludingWish(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Headphones")

	t.Run("the wish's own name, excluding itself, is unique", func(t *testing.T) {
		ok, err := VerifyUniqueWishNameInWishlistExcludingWish("Headphones", wishlist.ID, wish.ID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !ok {
			t.Error("expected the wish's own name to be considered unique when excluding itself")
		}
	})

	t.Run("a genuinely new name is unique", func(t *testing.T) {
		ok, err := VerifyUniqueWishNameInWishlistExcludingWish("Something Else", wishlist.ID, wish.ID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !ok {
			t.Error("expected a new name to be unique")
		}
	})

	t.Run("a name used by a different wish is not unique", func(t *testing.T) {
		createWishForOwner(t, wishlist.ID, owner.ID, "Watch")
		ok, err := VerifyUniqueWishNameInWishlistExcludingWish("Watch", wishlist.ID, wish.ID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ok {
			t.Error("expected the name of a different wish to not be unique")
		}
	})
}

func TestVerifyUniqueWishNameInWishlistIgnoringCase(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	otherWishlist := createTestWishlist(t, owner.ID)
	wish := createWishForOwner(t, wishlist.ID, owner.ID, "Headphones")
	deleted := createWishForOwner(t, wishlist.ID, owner.ID, "Old watch")
	if r := Instance.Model(&models.Wish{}).Where("wishes.id = ?", deleted.ID).Update("enabled", false); r.Error != nil {
		t.Fatalf("failed to delete wish: %v", r.Error)
	}

	cases := []struct {
		name       string
		wishName   string
		wishlistID uuid.UUID
		exclude    uuid.UUID
		want       bool
	}{
		{"a new name", "Something else", wishlist.ID, uuid.Nil, true},
		{"the same name", "Headphones", wishlist.ID, uuid.Nil, false},
		{"the same name in other capitals", "hEADPHONES", wishlist.ID, uuid.Nil, false},
		{"the wish's own name, excluding itself", "headphones", wishlist.ID, wish.ID, true},
		{"the name on another wishlist", "Headphones", otherWishlist.ID, uuid.Nil, true},
		{"the name of a deleted wish", "old watch", wishlist.ID, uuid.Nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := VerifyUniqueWishNameInWishlistIgnoringCase(c.wishName, c.wishlistID, c.exclude)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != c.want {
				t.Errorf("unique = %v, want %v", got, c.want)
			}
		})
	}
}

func TestCreateWishlistInDBFailure(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	if err := Instance.Migrator().DropTable(&models.Wishlist{}); err != nil {
		t.Fatalf("failed to drop wishlists table: %v", err)
	}

	now := time.Now()
	wishlist := models.Wishlist{Name: "Test", Enabled: true, OwnerID: owner.ID, Date: &now}
	wishlist.ID = uuid.New()
	if _, err := CreateWishlistInDB(wishlist); err == nil {
		t.Error("expected an error when the wishlists table is unavailable")
	}
}

func TestCreateWishlistCollaboratorInDBFailure(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	if err := Instance.Migrator().DropTable(&models.WishlistCollaborator{}); err != nil {
		t.Fatalf("failed to drop wishlist_collaborators table: %v", err)
	}

	collab := models.WishlistCollaborator{UserID: collaborator.ID, WishlistID: wishlist.ID, Enabled: true}
	collab.ID = uuid.New()
	if err := CreateWishlistCollaboratorInDB(collab); err == nil {
		t.Error("expected an error when the wishlist_collaborators table is unavailable")
	}
}

func TestCreateWishlistMembershipInDBFailure(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	if err := Instance.Migrator().DropTable(&models.WishlistMembership{}); err != nil {
		t.Fatalf("failed to drop wishlist_memberships table: %v", err)
	}

	membership := models.WishlistMembership{GroupID: group.ID, WishlistID: wishlist.ID, Enabled: true}
	membership.ID = uuid.New()
	if _, err := CreateWishlistMembershipInDB(membership); err == nil {
		t.Error("expected an error when the wishlist_memberships table is unavailable")
	}
}

func TestWishlistQueriesFailOnClosedDB(t *testing.T) {
	runClosedDBCases(t, map[string]func() error{
		"UpdateWishlistInDB": func() error {
			_, err := UpdateWishlistInDB(models.Wishlist{})
			return err
		},
		"CreateWishlistInDB": func() error {
			_, err := CreateWishlistInDB(models.Wishlist{})
			return err
		},
		"GetWishlistByWishlistID": func() error {
			_, _, err := GetWishlistByWishlistID(uuid.New())
			return err
		},
		"GetWishlistCollaboratorsFromWishlist": func() error {
			_, err := GetWishlistCollaboratorsFromWishlist(uuid.New())
			return err
		},
		"GetWishlistCollaboratorByUserIDAndWishlistID": func() error {
			_, err := GetWishlistCollaboratorByUserIDAndWishlistID(uuid.New(), uuid.New())
			return err
		},
		"CreateWishlistCollaboratorInDB": func() error {
			return CreateWishlistCollaboratorInDB(models.WishlistCollaborator{})
		},
		"VerifyWishlistCollaboratorToWishlist": func() error {
			_, err := VerifyWishlistCollaboratorToWishlist(uuid.New(), uuid.New())
			return err
		},
		"DeleteWishlistCollaboratorByWishlistCollaboratorID": func() error {
			return DeleteWishlistCollaboratorByWishlistCollaboratorID(uuid.New())
		},
		"GetWishlistsByUserIDThroughWishlistCollaborations": func() error {
			_, err := GetWishlistsByUserIDThroughWishlistCollaborations(uuid.New())
			return err
		},
		"GetWishlistsByUserIDThroughWishlistMemberships": func() error {
			_, err := GetWishlistsByUserIDThroughWishlistMemberships(uuid.New())
			return err
		},
		"GetWishlistsFromGroup": func() error {
			_, err := GetWishlistsFromGroup(uuid.New())
			return err
		},
		"GetOwnedWishlists": func() error {
			_, err := GetOwnedWishlists(uuid.New())
			return err
		},
		"GetWishlist": func() error {
			_, err := GetWishlist(uuid.New())
			return err
		},
		"VerifyUniqueWishNameInWishlist": func() error {
			_, err := VerifyUniqueWishNameInWishlist("x", uuid.New())
			return err
		},
		"VerifyUniqueWishNameInWishlistExcludingWish": func() error {
			_, err := VerifyUniqueWishNameInWishlistExcludingWish("x", uuid.New(), uuid.New())
			return err
		},
		"VerifyUniqueWishNameInWishlistIgnoringCase": func() error {
			_, err := VerifyUniqueWishNameInWishlistIgnoringCase("x", uuid.New(), uuid.Nil)
			return err
		},
		"VerifyUniqueWishlistNameForUser": func() error {
			_, err := VerifyUniqueWishlistNameForUser("x", uuid.New())
			return err
		},
		"GetWishlistOwner": func() error {
			_, err := GetWishlistOwner(uuid.New())
			return err
		},
		"VerifyUserMembershipToGroupMembershipToWishlist": func() error {
			_, err := VerifyUserMembershipToGroupMembershipToWishlist(uuid.New(), uuid.New())
			return err
		},
		"VerifyUserOwnershipToWishlist": func() error {
			_, err := VerifyUserOwnershipToWishlist(uuid.New(), uuid.New())
			return err
		},
		"GetMembershipIDForGroupToWishlist": func() error {
			_, _, err := GetMembershipIDForGroupToWishlist(uuid.New(), uuid.New())
			return err
		},
		"GetPublicWishListByWishlistHash": func() error {
			_, _, err := GetPublicWishListByWishlistHash(uuid.New())
			return err
		},
		"CreateWishlistMembershipInDB": func() error {
			_, err := CreateWishlistMembershipInDB(models.WishlistMembership{})
			return err
		},
	})
}

func TestWishlistLookupsWithNoMatch(t *testing.T) {
	setupTestDB(t)
	missing := uuid.New()

	if err := DeleteWishlistCollaboratorByWishlistCollaboratorID(missing); err == nil {
		t.Error("DeleteWishlistCollaboratorByWishlistCollaboratorID: expected error for an unknown collaborator")
	}
	if wishlists, err := GetWishlistsFromGroup(missing); err != nil || wishlists == nil || len(wishlists) != 0 {
		t.Errorf("GetWishlistsFromGroup = (%v, %v), want an empty non-nil slice", wishlists, err)
	}
	if owner, err := GetWishlistOwner(missing); !errors.Is(err, ErrWishlistNotFound) || owner != uuid.Nil {
		t.Errorf("GetWishlistOwner = (%v, %v), want ErrWishlistNotFound and no owner", owner, err)
	}
	if found, _, err := GetMembershipIDForGroupToWishlist(missing, uuid.New()); err != nil || found {
		t.Errorf("GetMembershipIDForGroupToWishlist = (found=%v, %v), want not found and no error", found, err)
	}
}

func TestWishlistWritesRejectWrongRowCount(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	existing := createTestWishlist(t, owner.ID)
	for _, table := range []string{"wishlists", "wishlist_collaborators", "wishlist_memberships"} {
		forceRowsAffected(t, "create", table, 0)
	}
	// Save falls back to an upsert when its UPDATE touches nothing, so both
	// paths have to report zero rows to reach the check.
	forceRowsAffected(t, "update", "wishlists", 0)

	if _, err := UpdateWishlistInDB(existing); err == nil || err.Error() != "Wishlist not changed in database." {
		t.Errorf("UpdateWishlistInDB error = %v, want \"Wishlist not changed in database.\"", err)
	}

	now := time.Now()
	wishlist := models.Wishlist{Name: "w", Enabled: true, OwnerID: owner.ID, Date: &now}
	wishlist.ID = uuid.New()
	if _, err := CreateWishlistInDB(wishlist); err == nil || err.Error() != "Wishlist not added to database." {
		t.Errorf("CreateWishlistInDB error = %v, want \"Wishlist not added to database.\"", err)
	}

	collaborator := models.WishlistCollaborator{WishlistID: existing.ID, UserID: owner.ID, Enabled: true}
	collaborator.ID = uuid.New()
	if err := CreateWishlistCollaboratorInDB(collaborator); err == nil || err.Error() != "Wishlist not added to database." {
		t.Errorf("CreateWishlistCollaboratorInDB error = %v, want \"Wishlist not added to database.\"", err)
	}

	membership := models.WishlistMembership{WishlistID: existing.ID, GroupID: uuid.New(), Enabled: true}
	membership.ID = uuid.New()
	if _, err := CreateWishlistMembershipInDB(membership); err == nil || err.Error() != "Wishlist not added to database." {
		t.Errorf("CreateWishlistMembershipInDB error = %v, want \"Wishlist not added to database.\"", err)
	}
}

// A deleted wishlist has no owner as far as callers are concerned: the lookup
// reports ErrWishlistNotFound, so handlers can answer 400 rather than 500.
func TestGetWishlistOwner_DisabledWishlist(t *testing.T) {
	setupTestDB(t)

	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	if err := DeleteWishlist(wishlist.ID); err != nil {
		t.Fatalf("failed to delete wishlist: %v", err)
	}

	if got, err := GetWishlistOwner(wishlist.ID); !errors.Is(err, ErrWishlistNotFound) || got != uuid.Nil {
		t.Errorf("GetWishlistOwner = (%v, %v), want ErrWishlistNotFound and no owner", got, err)
	}
}

func addMember(t *testing.T, groupID, userID uuid.UUID) {
	t.Helper()
	membership := models.GroupMembership{GroupID: groupID, MemberID: userID, Enabled: true}
	membership.ID = uuid.New()
	if _, err := CreateGroupMembershipInDB(membership); err != nil {
		t.Fatalf("CreateGroupMembershipInDB: %v", err)
	}
}

func shareWithGroup(t *testing.T, wishlistID, groupID uuid.UUID) {
	t.Helper()
	membership := models.WishlistMembership{WishlistID: wishlistID, GroupID: groupID, Enabled: true}
	membership.ID = uuid.New()
	if _, err := CreateWishlistMembershipInDB(membership); err != nil {
		t.Fatalf("CreateWishlistMembershipInDB: %v", err)
	}
}

func TestGetWishlistGroupsWithoutMember(t *testing.T) {
	setupTestDB(t)
	owner, user := createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	shared, notShared, without, left := createTestGroup(t, owner.ID), createTestGroup(t, owner.ID), createTestGroup(t, owner.ID), createTestGroup(t, owner.ID)
	for _, group := range []models.Group{shared, notShared, without} {
		addMember(t, group.ID, owner.ID)
	}
	addMember(t, shared.ID, user.ID)
	shareWithGroup(t, wishlist.ID, shared.ID)
	shareWithGroup(t, wishlist.ID, without.ID)
	// Shared with, but the owner isn't in it: it doesn't count.
	shareWithGroup(t, wishlist.ID, left.ID)

	groups, err := GetWishlistGroupsWithoutMember(wishlist.ID, owner.ID, user.ID)
	if err != nil {
		t.Fatalf("GetWishlistGroupsWithoutMember: %v", err)
	}
	if len(groups) != 1 || groups[0].ID != without.ID {
		t.Errorf("groups = %+v, want only the owner's shared group the user isn't in", groups)
	}

	addMember(t, without.ID, user.ID)
	if groups, err := GetWishlistGroupsWithoutMember(wishlist.ID, owner.ID, user.ID); err != nil || len(groups) != 0 {
		t.Errorf("groups = %+v (%v), want none once the user is in every group", groups, err)
	}
}

// A soft-deleted membership, of the owner or the user in a group or of the
// list in a group, doesn't count.
func TestGetWishlistGroupsWithoutMemberIgnoresDeletedMemberships(t *testing.T) {
	setupTestDB(t)
	owner, user := createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addMember(t, group.ID, owner.ID)
	addMember(t, group.ID, user.ID)
	shareWithGroup(t, wishlist.ID, group.ID)
	without := func() []models.Group {
		t.Helper()
		groups, err := GetWishlistGroupsWithoutMember(wishlist.ID, owner.ID, user.ID)
		if err != nil {
			t.Fatalf("GetWishlistGroupsWithoutMember: %v", err)
		}
		return groups
	}
	if groups := without(); len(groups) != 0 {
		t.Fatalf("groups = %+v, want none while the user is in the group", groups)
	}

	// The user's membership deleted: the group counts against them.
	if err := Instance.Where("group_id = ? AND member_id = ?", group.ID, user.ID).Delete(&models.GroupMembership{}).Error; err != nil {
		t.Fatal(err)
	}
	if groups := without(); len(groups) != 1 || groups[0].ID != group.ID {
		t.Errorf("groups = %+v, want the group the user's deleted membership was in", groups)
	}

	// The owner's membership deleted too: the owner no longer sees the
	// list shared there, so it doesn't count.
	if err := Instance.Where("group_id = ? AND member_id = ?", group.ID, owner.ID).Delete(&models.GroupMembership{}).Error; err != nil {
		t.Fatal(err)
	}
	if groups := without(); len(groups) != 0 {
		t.Errorf("groups = %+v, want none once the owner's membership is deleted", groups)
	}

	// The list's membership deleted, with the owner back in the group: the
	// list isn't shared there any more.
	addMember(t, group.ID, owner.ID)
	if err := Instance.Where("wishlist_id = ? AND group_id = ?", wishlist.ID, group.ID).Delete(&models.WishlistMembership{}).Error; err != nil {
		t.Fatal(err)
	}
	if groups := without(); len(groups) != 0 {
		t.Errorf("groups = %+v, want none once the list's membership is deleted", groups)
	}
}

// Only a collaborator on the list, or someone who shares a group with the
// owner, may receive it; soft-deleted or disabled rows don't connect anyone.
func TestWishlistTransferCandidates(t *testing.T) {
	setupTestDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	collaborator, member, stranger := createTestUser(t), createTestUser(t), createTestUser(t)
	deletedCollaborator, deletedMember, disabledCollaborator, ownerLeft := createTestUser(t), createTestUser(t), createTestUser(t), createTestUser(t)

	addCollaborator := func(userID uuid.UUID, enabled bool) {
		t.Helper()
		row := models.WishlistCollaborator{UserID: userID, WishlistID: wishlist.ID, Enabled: true}
		row.ID = uuid.New()
		if err := CreateWishlistCollaboratorInDB(row); err != nil {
			t.Fatal(err)
		}
		if !enabled {
			if err := Instance.Model(&models.WishlistCollaborator{}).Where("id = ?", row.ID).Update("enabled", false).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	addCollaborator(collaborator.ID, true)
	addCollaborator(deletedCollaborator.ID, true)
	if err := Instance.Where("user_id = ?", deletedCollaborator.ID).Delete(&models.WishlistCollaborator{}).Error; err != nil {
		t.Fatal(err)
	}
	addCollaborator(disabledCollaborator.ID, false)

	group := createTestGroup(t, owner.ID)
	addMember(t, group.ID, owner.ID)
	addMember(t, group.ID, member.ID)
	addMember(t, group.ID, deletedMember.ID)
	if err := Instance.Where("group_id = ? AND member_id = ?", group.ID, deletedMember.ID).Delete(&models.GroupMembership{}).Error; err != nil {
		t.Fatal(err)
	}
	// A group the owner's membership of was deleted: its members aren't
	// connected to them through it.
	left := createTestGroup(t, owner.ID)
	addMember(t, left.ID, owner.ID)
	addMember(t, left.ID, ownerLeft.ID)
	if err := Instance.Where("group_id = ? AND member_id = ?", left.ID, owner.ID).Delete(&models.GroupMembership{}).Error; err != nil {
		t.Fatal(err)
	}

	users, err := GetWishlistTransferCandidates(wishlist.ID, owner.ID)
	if err != nil {
		t.Fatalf("GetWishlistTransferCandidates: %v", err)
	}
	got := map[uuid.UUID]bool{}
	for _, user := range users {
		got[user.ID] = true
		if user.Password != nil {
			t.Errorf("user %v isn't redacted", user.ID)
		}
	}
	if len(users) != 2 || !got[collaborator.ID] || !got[member.ID] {
		t.Errorf("candidates = %v, want only the collaborator and the group member", got)
	}

	for name, c := range map[string]struct {
		user models.User
		want bool
	}{
		"collaborator":          {collaborator, true},
		"group member":          {member, true},
		"stranger":              {stranger, false},
		"deleted collaborator":  {deletedCollaborator, false},
		"disabled collaborator": {disabledCollaborator, false},
		"deleted membership":    {deletedMember, false},
		"group the owner left":  {ownerLeft, false},
		"the owner":             {owner, false},
	} {
		if ok, err := IsWishlistTransferCandidate(wishlist.ID, owner.ID, c.user.ID); err != nil || ok != c.want {
			t.Errorf("%s: IsWishlistTransferCandidate = %v (%v), want %v", name, ok, err, c.want)
		}
	}
}

func TestTransferWishlist(t *testing.T) {
	setupTestDB(t)
	owner, newOwner := createTestUser(t), createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	collab := models.WishlistCollaborator{UserID: newOwner.ID, WishlistID: wishlist.ID, Enabled: true}
	collab.ID = uuid.New()
	if err := CreateWishlistCollaboratorInDB(collab); err != nil {
		t.Fatalf("CreateWishlistCollaboratorInDB: %v", err)
	}

	if err := TransferWishlist(wishlist.ID, owner.ID, newOwner.ID); err != nil {
		t.Fatalf("TransferWishlist: %v", err)
	}
	if got, err := GetWishlistOwner(wishlist.ID); err != nil || got != newOwner.ID {
		t.Errorf("owner = %v (%v), want %v", got, err, newOwner.ID)
	}
	if ok, err := VerifyWishlistCollaboratorToWishlist(wishlist.ID, owner.ID); err != nil || !ok {
		t.Errorf("former owner a collaborator = %v (%v), want true", ok, err)
	}
	if ok, err := VerifyWishlistCollaboratorToWishlist(wishlist.ID, newOwner.ID); err != nil || ok {
		t.Errorf("new owner still a collaborator = %v (%v), want false", ok, err)
	}

	// Only the owner can hand it over.
	if err := TransferWishlist(wishlist.ID, owner.ID, createTestUser(t).ID); !errors.Is(err, ErrWishlistNotFound) {
		t.Errorf("transfer by the former owner = %v, want ErrWishlistNotFound", err)
	}
}

// Each step failing rolls the whole transfer back.
func TestTransferWishlistFailures(t *testing.T) {
	cases := []struct{ name, kind, table string }{
		{"owner", "update", "wishlists"},
		{"new owner's collaboration", "update", "wishlist_collaborators"},
		{"former owner's collaboration", "create", "wishlist_collaborators"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupTestDB(t)
			owner, newOwner := createTestUser(t), createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			injectFault(t, tc.kind, tc.table, 0)
			if err := TransferWishlist(wishlist.ID, owner.ID, newOwner.ID); err == nil {
				t.Fatal("TransferWishlist succeeded despite the fault")
			}
			if got, err := GetWishlistOwner(wishlist.ID); err != nil || got != owner.ID {
				t.Errorf("owner = %v (%v), want it unchanged", got, err)
			}
		})
	}
}

func TestGetWishlistGroupsWithoutMemberFailure(t *testing.T) {
	setupTestDB(t)
	injectFault(t, "query", "groups", 0)
	if _, err := GetWishlistGroupsWithoutMember(uuid.New(), uuid.New(), uuid.New()); err == nil {
		t.Error("GetWishlistGroupsWithoutMember succeeded despite the fault")
	}
}
