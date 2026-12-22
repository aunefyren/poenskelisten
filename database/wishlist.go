package database

import (
	"aunefyren/poenskelisten/models"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ErrWishlistNotFound means the lookup ran but matched no enabled wishlist, as
// opposed to the query itself failing.
var ErrWishlistNotFound = errors.New("Wishlist not found.")

// Update values in wishlist object in DB
func UpdateWishlistInDB(wishlist models.Wishlist) (models.Wishlist, error) {
	wishlistRecord := Instance.Save(&wishlist)

	if wishlistRecord.Error != nil {
		return wishlist, wishlistRecord.Error
	}
	if wishlistRecord.RowsAffected != 1 {
		return wishlist, errors.New("Wishlist not changed in database.")
	}

	return wishlist, nil
}

// Create wishlist in DB
func CreateWishlistInDB(wishlistDB models.Wishlist) (wishlist models.Wishlist, err error) {
	record := Instance.Create(&wishlistDB)

	if record.Error != nil {
		return wishlistDB, record.Error
	}

	if record.RowsAffected != 1 {
		return wishlistDB, errors.New("Wishlist not added to database.")
	}

	return wishlistDB, err
}

// Get wishlist by wishlist ID
func GetWishlistByWishlistID(wishlistID uuid.UUID) (bool, models.Wishlist, error) {

	var wishlist models.Wishlist

	wishlistRecord := Instance.
		Where("id = ? AND enabled = ?", wishlistID, true).
		Find(&wishlist)

	if wishlistRecord.Error != nil {
		return false, models.Wishlist{}, wishlistRecord.Error
	} else if wishlistRecord.RowsAffected != 1 {
		return false, models.Wishlist{}, nil
	}

	return true, wishlist, nil

}

// Get wishlist collaborators who are members of wishlist
func GetWishlistCollaboratorsFromWishlist(WishlistID uuid.UUID) (WishlistCollaborator []models.WishlistCollaborator, err error) {
	WishlistCollaborator = []models.WishlistCollaborator{}

	userRecords := Instance.
		Where("wishlist_collaborators.enabled = ?", true).
		Joins("JOIN users ON wishlist_collaborators.user_id = users.id").
		Where("users.enabled = ?", true).
		Joins("JOIN wishlists ON wishlist_collaborators.wishlist_id = wishlists.id").
		Where("wishlists.enabled = ? AND wishlists.id = ?", true, WishlistID).
		Find(&WishlistCollaborator)

	if userRecords.Error != nil {
		return WishlistCollaborator, userRecords.Error
	}

	return WishlistCollaborator, nil
}

// Get wishlist collaborator by id
func GetWishlistCollaboratorByUserIDAndWishlistID(WishlistID uuid.UUID, UserID uuid.UUID) (WishlistCollaborator models.WishlistCollaborator, err error) {
	WishlistCollaborator = models.WishlistCollaborator{}

	userRecords := Instance.
		Where("wishlist_collaborators.enabled = ?", true).
		Joins("JOIN users ON wishlist_collaborators.user_id = users.id").
		Where("users.enabled = ? AND users.id = ?", true, UserID).
		Joins("JOIN wishlists ON wishlist_collaborators.wishlist_id = wishlists.id").
		Where("wishlists.enabled = ? AND wishlists.id = ?", true, WishlistID).
		Find(&WishlistCollaborator)

	if userRecords.Error != nil {
		return WishlistCollaborator, userRecords.Error
	}

	return WishlistCollaborator, nil
}

// Create wishlist collaborator in DB
func CreateWishlistCollaboratorInDB(wishlistCollaborator models.WishlistCollaborator) error {
	record := Instance.Create(&wishlistCollaborator)

	if record.Error != nil {
		return record.Error
	}

	if record.RowsAffected != 1 {
		return errors.New("Wishlist not added to database.")
	}

	return nil
}

// Verify if a group id is a member of a wishlist
func VerifyWishlistCollaboratorToWishlist(WishlistID uuid.UUID, UserID uuid.UUID) (verified bool, err error) {
	verified = false
	err = nil
	WishlistCollaborator := models.WishlistCollaborator{}

	wishlistMembershipRecord := Instance.
		Where("wishlist_collaborators.enabled = ? AND wishlist_collaborators.wishlist_id = ? AND wishlist_collaborators.user_id = ?", true, WishlistID, UserID).
		Joins("JOIN users ON wishlist_collaborators.user_id = users.id").
		Where("users.enabled = ?", true).
		Joins("JOIN wishlists ON wishlist_collaborators.wishlist_id = wishlists.id").
		Where("wishlists.enabled = ?", true).
		Find(&WishlistCollaborator)

	if wishlistMembershipRecord.Error != nil {
		return verified, wishlistMembershipRecord.Error
	} else if wishlistMembershipRecord.RowsAffected != 1 {
		return verified, err
	}

	return true, err
}

// Set wishlist membership to disabled
func DeleteWishlistCollaboratorByWishlistCollaboratorID(WishlistCollaboratorID uuid.UUID) (err error) {
	wishlistCollaborator := models.WishlistCollaborator{}

	wishlistMembershipRecords := Instance.
		Model(wishlistCollaborator).
		Where("id = ?", WishlistCollaboratorID).
		Update("enabled", false)

	if wishlistMembershipRecords.Error != nil {
		return wishlistMembershipRecords.Error
	}
	if wishlistMembershipRecords.RowsAffected != 1 {
		return errors.New("Failed to delete wishlist collaboration in database.")
	}

	return nil
}

// Get all wishlists a user is an owner of
func GetWishlistsByUserIDThroughWishlistCollaborations(UserID uuid.UUID) (wishlists []models.Wishlist, err error) {
	wishlists = []models.Wishlist{}
	err = nil

	// Order("wishlists.date desc, wishlists.name").
	wishlistRecords := Instance.
		Where("wishlists.enabled = ?", true).
		Joins("JOIN wishlist_collaborators ON wishlists.id = wishlist_collaborators.wishlist_id").
		Where("wishlist_collaborators.enabled = ? AND wishlist_collaborators.user_id = ?", true, UserID).
		Joins("JOIN users ON wishlist_collaborators.user_id = users.id").
		Where("users.enabled = ?", true).
		Find(&wishlists)

	if wishlistRecords.Error != nil {
		return []models.Wishlist{}, wishlistRecords.Error
	}

	return wishlists, err
}

// Get all wishlists a user is a member of
func GetWishlistsByUserIDThroughWishlistMemberships(UserID uuid.UUID) (wishlists []models.Wishlist, err error) {
	wishlists = []models.Wishlist{}

	wishlistRecords := Instance.
		Distinct().
		Where("wishlists.enabled = ?", true).
		Joins("JOIN wishlist_memberships ON wishlists.id = wishlist_memberships.wishlist_id").
		Where("wishlist_memberships.enabled = ?", true).
		Joins("JOIN groups ON wishlist_memberships.group_id = groups.id").
		Where("groups.enabled = ?", true).
		Joins("JOIN group_memberships ON groups.id = group_memberships.group_id").
		Where("group_memberships.enabled = ?", true).
		Joins("JOIN users ON group_memberships.member_id = users.id").
		Where("users.enabled = ? AND users.id = ?", true, UserID).
		Order("wishlists.date desc, wishlists.name").
		Find(&wishlists)

	if wishlistRecords.Error != nil {
		return []models.Wishlist{}, wishlistRecords.Error
	}

	return wishlists, err
}

// Get all wishlists in groups
func GetWishlistsFromGroup(GroupID uuid.UUID) ([]models.Wishlist, error) {
	var wishlists []models.Wishlist

	wishlistRecords := Instance.
		Where("wishlists.enabled = ?", true).
		Joins("JOIN wishlist_memberships ON wishlist_memberships.wishlist_id = wishlists.id").
		Where("wishlist_memberships.enabled = ? AND wishlist_memberships.group_id = ?", true, GroupID).
		Joins("JOIN groups ON wishlist_memberships.group_id = groups.ID").
		Where("groups.enabled = ?", true).
		Joins("JOIN users ON wishlists.owner_id = users.id").
		Where("users.enabled = ?", true).
		Find(&wishlists)

	if wishlistRecords.Error != nil {
		return []models.Wishlist{}, wishlistRecords.Error
	} else if wishlistRecords.RowsAffected == 0 {
		return []models.Wishlist{}, nil
	}

	return wishlists, nil
}

// Get all wishlists a user is an owner of
func GetOwnedWishlists(UserID uuid.UUID) (wishlists []models.Wishlist, err error) {
	wishlists = []models.Wishlist{}

	wishlistRecords := Instance.
		Distinct().
		Where("wishlists.enabled = ? AND wishlists.owner_id = ?", true, UserID).
		Joins("JOIN users ON users.id = wishlists.owner_id").
		Where("users.enabled = ?", true).
		Order("wishlists.date desc, wishlists.name").
		Find(&wishlists)

	if wishlistRecords.Error != nil {
		return []models.Wishlist{}, wishlistRecords.Error
	}

	return wishlists, err
}

// Get all wishlists a user is an owner of
func GetWishlist(WishlistID uuid.UUID) (models.Wishlist, error) {
	var wishlist models.Wishlist

	wishlistRecords := Instance.
		Where("id = ? AND enabled = ?", WishlistID, true).
		Find(&wishlist)

	if wishlistRecords.Error != nil {
		return models.Wishlist{}, wishlistRecords.Error
	} else if wishlistRecords.RowsAffected != 1 {
		return models.Wishlist{}, ErrWishlistNotFound
	}

	return wishlist, nil
}

// Verify if a wish name in wishlist is unique
func VerifyUniqueWishNameInWishlist(WishName string, WishlistID uuid.UUID) (bool, error) {
	var wish models.Wish

	wishesRecord := Instance.
		Joins("JOIN wishlist_wishes ON wishlist_wishes.wish_id = wishes.id AND wishlist_wishes.deleted_at IS NULL").
		Where("wishes.enabled = ? AND wishlist_wishes.wishlist_id = ? AND wishes.name = ?", true, WishlistID, WishName).
		Find(&wish)

	if wishesRecord.Error != nil {
		return false, wishesRecord.Error
	} else if wishesRecord.RowsAffected != 0 {
		return false, nil
	}
	return true, nil
}

// Verify if a wish name in wishlist is unique, ignoring the wish being updated
func VerifyUniqueWishNameInWishlistExcludingWish(WishName string, WishlistID uuid.UUID, WishID uuid.UUID) (bool, error) {
	var wish models.Wish

	wishesRecord := Instance.
		Joins("JOIN wishlist_wishes ON wishlist_wishes.wish_id = wishes.id AND wishlist_wishes.deleted_at IS NULL").
		Where("wishes.enabled = ? AND wishlist_wishes.wishlist_id = ? AND wishes.name = ? AND wishes.id <> ?", true, WishlistID, WishName, WishID).
		Find(&wish)

	if wishesRecord.Error != nil {
		return false, wishesRecord.Error
	} else if wishesRecord.RowsAffected != 0 {
		return false, nil
	}
	return true, nil
}

// VerifyUniqueWishNameInWishlistIgnoringCase reports whether no enabled wish
// on the wishlist other than excludeWishID has the name, ignoring case, so
// "Lego set" and "lego set" can't both be on one list. Pass uuid.Nil to exclude
// nothing: no wish has that ID. Only the MCP tools use it so far; the web app
// still compares names exactly (#174). SQLite's LOWER only folds ASCII.
func VerifyUniqueWishNameInWishlistIgnoringCase(wishName string, wishlistID uuid.UUID, excludeWishID uuid.UUID) (bool, error) {
	var count int64

	record := Instance.
		Model(&models.Wish{}).
		Joins("JOIN wishlist_wishes ON wishlist_wishes.wish_id = wishes.id AND wishlist_wishes.deleted_at IS NULL").
		Where("wishes.enabled = ? AND wishlist_wishes.wishlist_id = ? AND LOWER(wishes.name) = LOWER(?) AND wishes.id <> ?", true, wishlistID, wishName, excludeWishID).
		Count(&count)

	if record.Error != nil {
		return false, record.Error
	}
	return count == 0, nil
}

// Verify if a wishlist name in group is unique
func VerifyUniqueWishlistNameForUser(WishlistName string, UserID uuid.UUID) (bool, error) {
	var wishlist models.Wishlist

	wishlistRecord := Instance.
		Where("enabled = ? AND owner_id = ? AND name = ?", true, UserID, WishlistName).
		Find(&wishlist)

	if wishlistRecord.Error != nil {
		return false, wishlistRecord.Error
	} else if wishlistRecord.RowsAffected != 0 {
		return false, nil
	}
	return true, nil
}

// Get owner id of wishlist
func GetWishlistOwner(WishlistID uuid.UUID) (uuid.UUID, error) {
	var wishlist models.Wishlist

	wishlistRecord := Instance.
		Where("id = ? AND enabled = ?", WishlistID, true).
		Find(&wishlist)

	if wishlistRecord.Error != nil {
		return uuid.UUID{}, wishlistRecord.Error
	} else if wishlistRecord.RowsAffected != 1 {
		return uuid.UUID{}, ErrWishlistNotFound
	}

	return wishlist.OwnerID, nil
}

// GetMemberIDsOfWishlistGroups returns the users, each once, whose accounts
// are enabled and who are members of an enabled group that one of the
// enabled wishlists is shared with: everyone the lists are shared with,
// leaving out their owners and collaborators unless they are members too.
func GetMemberIDsOfWishlistGroups(wishlistIDs []uuid.UUID) ([]uuid.UUID, error) {
	memberIDs := []uuid.UUID{}
	if len(wishlistIDs) == 0 {
		return memberIDs, nil
	}
	err := Instance.Model(&models.WishlistMembership{}).
		Distinct("group_memberships.member_id").
		Joins("JOIN wishlists ON wishlists.id = wishlist_memberships.wishlist_id AND wishlists.enabled = ? AND wishlists.deleted_at IS NULL", true).
		Joins("JOIN groups ON groups.id = wishlist_memberships.group_id AND groups.enabled = ? AND groups.deleted_at IS NULL", true).
		Joins("JOIN group_memberships ON group_memberships.group_id = groups.id AND group_memberships.enabled = ? AND group_memberships.deleted_at IS NULL", true).
		Joins("JOIN users ON users.id = group_memberships.member_id AND users.enabled = ? AND users.deleted_at IS NULL", true).
		Where("wishlist_memberships.wishlist_id IN ? AND wishlist_memberships.enabled = ?", wishlistIDs, true).
		Pluck("group_memberships.member_id", &memberIDs).Error
	if err != nil {
		return []uuid.UUID{}, err
	}
	return memberIDs, nil
}

// Verify if a group ID is a member of a wishlist
func VerifyUserMembershipToGroupMembershipToWishlist(UserID uuid.UUID, WishlistID uuid.UUID) (bool, error) {
	var wishlistMembership models.WishlistMembership

	wishlistMembershipRecord := Instance.
		Where("wishlist_memberships.wishlist_id = ? AND wishlist_memberships.enabled = ?", WishlistID, true).
		Joins("JOIN groups ON groups.id = wishlist_memberships.group_id").
		Where("groups.enabled = ?", true).
		Joins("JOIN group_memberships ON group_memberships.group_id = groups.id").
		Where("group_memberships.enabled = ? AND group_memberships.member_id = ?", true, UserID).
		Joins("JOIN wishlists ON wishlists.id = wishlist_memberships.wishlist_id").
		Where("wishlists.enabled = ?", true).
		Find(&wishlistMembership)

	if wishlistMembershipRecord.Error != nil {
		return false, wishlistMembershipRecord.Error
	} else if wishlistMembershipRecord.RowsAffected != 1 {
		return false, nil
	}
	return true, nil
}

// Verify if a user ID is an owner of a wishlist
func VerifyUserOwnershipToWishlist(UserID uuid.UUID, WishlistID uuid.UUID) (bool, error) {
	var wishlist models.Wishlist

	wishlistRecord := Instance.
		Where("id = ? AND enabled = ? AND owner_id = ?", WishlistID, true, UserID).
		Find(&wishlist)

	if wishlistRecord.Error != nil {
		return false, wishlistRecord.Error
	} else if wishlistRecord.RowsAffected != 1 {
		return false, nil
	}

	return true, nil
}

func GetMembershipIDForGroupToWishlist(WishlistID uuid.UUID, GroupID uuid.UUID) (membershipFound bool, wishlistMembership models.WishlistMembership, err error) {
	wishlistMembership = models.WishlistMembership{}

	wishlistMembershipRecord := Instance.
		Where("wishlist_id = ? AND group_id = ? AND enabled = ?", WishlistID, GroupID, true).
		Find(&wishlistMembership)

	if wishlistMembershipRecord.Error != nil {
		return false, wishlistMembership, wishlistMembershipRecord.Error
	} else if wishlistMembershipRecord.RowsAffected != 1 {
		return false, wishlistMembership, nil
	}

	return true, wishlistMembership, err
}

// Get wishlist by wishlist ID
func GetPublicWishListByWishlistHash(wishlistHash uuid.UUID) (bool, models.Wishlist, error) {
	var wishlist models.Wishlist

	wishlistRecord := Instance.
		Where("public_hash = ? AND enabled = ? AND public = ?", wishlistHash, true, true).
		Find(&wishlist)

	if wishlistRecord.Error != nil {
		return false, models.Wishlist{}, wishlistRecord.Error
	} else if wishlistRecord.RowsAffected != 1 {
		return false, models.Wishlist{}, nil
	}

	return true, wishlist, nil
}

// Create wishlist in DB
func CreateWishlistMembershipInDB(wishlistMembership models.WishlistMembership) (newWishlistMembership models.WishlistMembership, err error) {
	record := Instance.Create(&wishlistMembership)

	if record.Error != nil {
		return wishlistMembership, record.Error
	}

	if record.RowsAffected != 1 {
		return wishlistMembership, errors.New("Wishlist not added to database.")
	}

	return wishlistMembership, err
}

// GetWishlistGroupsWithoutMember returns the groups a wishlist is shared with
// that its owner ownerID is in and userID isn't, by name. Those are the
// groups the owner sees the list shared with (GetGroupMembersFromWishlist);
// one they have left doesn't count. Creating a group always adds its creator
// as a member (CreateGroupWithMemberships), so a group the owner runs only
// drops out once they have left it.
func GetWishlistGroupsWithoutMember(wishlistID uuid.UUID, ownerID uuid.UUID, userID uuid.UUID) ([]models.Group, error) {
	groups := []models.Group{}
	err := Instance.
		Where("groups.enabled = ?", true).
		Where("groups.id IN (SELECT wishlist_memberships.group_id FROM wishlist_memberships WHERE wishlist_memberships.wishlist_id = ? AND wishlist_memberships.enabled = ? AND wishlist_memberships.deleted_at IS NULL)", wishlistID, true).
		Where("EXISTS (SELECT 1 FROM group_memberships WHERE group_memberships.group_id = groups.id AND group_memberships.member_id = ? AND group_memberships.enabled = ? AND group_memberships.deleted_at IS NULL)", ownerID, true).
		Where("NOT EXISTS (SELECT 1 FROM group_memberships WHERE group_memberships.group_id = groups.id AND group_memberships.member_id = ? AND group_memberships.enabled = ? AND group_memberships.deleted_at IS NULL)", userID, true).
		Order("groups.name ASC").
		Find(&groups).Error
	if err != nil {
		return []models.Group{}, err
	}
	return groups, nil
}

// transferCandidates scopes users to those ownerID may hand wishlistID to:
// enabled users other than ownerID who are an enabled collaborator on the
// list, or share an enabled group with ownerID. Only live, enabled rows
// count, so a removed collaborator or a left group doesn't.
func transferCandidates(wishlistID uuid.UUID, ownerID uuid.UUID) *gorm.DB {
	return Instance.Model(&models.User{}).
		Where("users.enabled = ? AND users.id <> ?", true, ownerID).
		Where(`EXISTS (SELECT 1 FROM wishlist_collaborators
				WHERE wishlist_collaborators.user_id = users.id AND wishlist_collaborators.wishlist_id = ?
				AND wishlist_collaborators.enabled = ? AND wishlist_collaborators.deleted_at IS NULL)
			OR EXISTS (SELECT 1 FROM group_memberships AS theirs
				JOIN group_memberships AS mine ON mine.group_id = theirs.group_id
				JOIN groups ON groups.id = theirs.group_id
				WHERE theirs.member_id = users.id AND theirs.enabled = ? AND theirs.deleted_at IS NULL
				AND mine.member_id = ? AND mine.enabled = ? AND mine.deleted_at IS NULL
				AND groups.enabled = ? AND groups.deleted_at IS NULL)`,
			wishlistID, true, true, ownerID, true, true)
}

// GetWishlistTransferCandidates returns, redacted and by name, the users
// ownerID may hand wishlistID to (see transferCandidates).
func GetWishlistTransferCandidates(wishlistID uuid.UUID, ownerID uuid.UUID) ([]models.User, error) {
	users := []models.User{}
	err := transferCandidates(wishlistID, ownerID).
		Order("users.first_name ASC, users.last_name ASC").
		Find(&users).Error
	if err != nil {
		return []models.User{}, err
	}
	for i := range users {
		users[i] = RedactUserObject(users[i])
	}
	return users, nil
}

// IsWishlistTransferCandidate reports whether ownerID may hand wishlistID to
// userID (see transferCandidates).
func IsWishlistTransferCandidate(wishlistID uuid.UUID, ownerID uuid.UUID, userID uuid.UUID) (bool, error) {
	var count int64
	err := transferCandidates(wishlistID, ownerID).
		Where("users.id = ?", userID).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// TransferWishlist makes toID the owner of a wishlist fromID owns. fromID
// stays on as a collaborator, and toID stops being one. It checks only that
// fromID still owns the list: the caller must already have checked that toID
// is an existing, enabled user, has no list of that name, and is in every
// one of fromID's groups the list is shared with.
func TransferWishlist(wishlistID uuid.UUID, fromID uuid.UUID, toID uuid.UUID) error {
	return Instance.Transaction(func(tx *gorm.DB) error {
		record := tx.Model(&models.Wishlist{}).
			Where("wishlists.id = ? AND wishlists.owner_id = ? AND wishlists.enabled = ?", wishlistID, fromID, true).
			Update("owner_id", toID)
		if record.Error != nil {
			return record.Error
		} else if record.RowsAffected != 1 {
			return ErrWishlistNotFound
		}

		err := tx.Model(&models.WishlistCollaborator{}).
			Where("wishlist_collaborators.wishlist_id = ? AND wishlist_collaborators.user_id = ? AND wishlist_collaborators.enabled = ?", wishlistID, toID, true).
			Update("enabled", false).Error
		if err != nil {
			return err
		}

		collaborator := models.WishlistCollaborator{UserID: fromID, WishlistID: wishlistID, Enabled: true}
		collaborator.ID = uuid.New()
		return tx.Create(&collaborator).Error
	})
}
