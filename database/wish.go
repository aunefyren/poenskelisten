package database

import (
	"aunefyren/poenskelisten/models"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	moderncsqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrWishNotOnWishlist means an enabled wish isn't placed on that wishlist, or
// the wishlist is deleted.
var ErrWishNotOnWishlist = errors.New("wish is not on that wishlist")

// ErrWishAlreadyOnWishlist means the wish is already placed on that wishlist.
var ErrWishAlreadyOnWishlist = errors.New("wish is already on that wishlist")

// ErrWishNotFound means there is no enabled wish with that ID.
var ErrWishNotFound = errors.New("wish not found")

// GetWishlistsByWishID returns the live wishlists an enabled wish is on, in
// the order it was placed on them. A deleted wishlist is left out: nobody can
// see or change a wish through it, so it mustn't count when deciding who may
// change the wish.
func GetWishlistsByWishID(wishID uuid.UUID) ([]models.Wishlist, error) {
	var wishlists []models.Wishlist

	err := Instance.
		Joins("JOIN wishlist_wishes ON wishlist_wishes.wishlist_id = wishlists.id").
		Joins("JOIN wishes ON wishes.id = wishlist_wishes.wish_id AND wishes.deleted_at IS NULL").
		Where("wishlists.enabled = ? AND wishes.enabled = ? AND wishes.id = ?", true, true, wishID).
		Order("wishlist_wishes.created_at ASC").
		Find(&wishlists).Error
	if err != nil {
		return []models.Wishlist{}, err
	}

	return wishlists, nil
}

// UserManagesAnyWishlistOfWish reports whether the user owns or
// collaborates on any live wishlist the wish is on. Deleted wishlists don't
// count, as they don't for changing the wish.
func UserManagesAnyWishlistOfWish(userID uuid.UUID, wishID uuid.UUID) (bool, error) {
	var count int64
	err := managedPlacements(userID).
		Where("wishlist_wishes.wish_id = ?", wishID).
		Count(&count).Error
	return count > 0, err
}

// managedPlacements queries the placements on live wishlists the user owns or
// collaborates on.
func managedPlacements(userID uuid.UUID) *gorm.DB {
	return Instance.Model(&models.WishlistWish{}).
		Joins("JOIN wishlists ON wishlists.id = wishlist_wishes.wishlist_id AND wishlists.enabled = ? AND wishlists.deleted_at IS NULL", true).
		Where(`(wishlists.owner_id = ? OR EXISTS (SELECT 1 FROM wishlist_collaborators
			JOIN users ON users.id = wishlist_collaborators.user_id AND users.enabled = ?
			WHERE wishlist_collaborators.wishlist_id = wishlists.id AND wishlist_collaborators.user_id = ?
			AND wishlist_collaborators.enabled = ? AND wishlist_collaborators.deleted_at IS NULL))`, userID, true, userID, true)
}

// GetWishPlacements returns every placement of a wish, on live and deleted
// wishlists alike, so a deleted wish's categories can all be tidied up.
func GetWishPlacements(wishID uuid.UUID) ([]models.WishlistWish, error) {
	var placements []models.WishlistWish

	err := Instance.
		Where("wishlist_wishes.wish_id = ?", wishID).
		Order("wishlist_wishes.created_at ASC").
		Find(&placements).Error
	if err != nil {
		return []models.WishlistWish{}, err
	}

	return placements, nil
}

// GetWishOnWishlist returns an enabled wish as it is placed on a live
// wishlist: its WishlistID and CategoryID are that placement's, not the
// first placement's that the wishes table mirrors. It returns nil when the
// wish isn't on that wishlist.
func GetWishOnWishlist(wishID uuid.UUID, wishlistID uuid.UUID) (*models.Wish, error) {
	var placement models.WishlistWish

	record := Instance.
		Joins("JOIN wishlists ON wishlists.id = wishlist_wishes.wishlist_id AND wishlists.deleted_at IS NULL").
		Where("wishlist_wishes.wish_id = ? AND wishlist_wishes.wishlist_id = ? AND wishlists.enabled = ?", wishID, wishlistID, true).
		Find(&placement)
	if record.Error != nil {
		return nil, record.Error
	} else if record.RowsAffected != 1 {
		return nil, nil
	}

	wish, err := GetWishByWishID(wishID)
	if err != nil || wish == nil {
		return nil, err
	}

	wish.WishlistID = placement.WishlistID
	wish.CategoryID = placement.CategoryID
	return wish, nil
}

// AddWishToWishlist places a wish on another wishlist with the given
// category there. Placing it twice returns ErrWishAlreadyOnWishlist.
func AddWishToWishlist(wishID uuid.UUID, wishlistID uuid.UUID, categoryID *uuid.UUID) error {
	placement := models.WishlistWish{WishlistID: wishlistID, WishID: wishID, CategoryID: categoryID}
	placement.ID = uuid.New()

	record := Instance.Create(&placement)
	if isUniqueViolation(record.Error) {
		return ErrWishAlreadyOnWishlist
	} else if record.Error != nil {
		return record.Error
	} else if record.RowsAffected != 1 {
		return errors.New("placement not added to database")
	}
	return nil
}

// RemoveWishFromWishlist takes a wish off one wishlist, and points the
// columns the wishes table mirrors at its next placement, if it has one.
func RemoveWishFromWishlist(wishID uuid.UUID, wishlistID uuid.UUID) error {
	return Instance.Transaction(func(tx *gorm.DB) error {
		record := tx.Unscoped().
			Where("wishlist_wishes.wish_id = ? AND wishlist_wishes.wishlist_id = ?", wishID, wishlistID).
			Delete(&models.WishlistWish{})
		if record.Error != nil {
			return record.Error
		} else if record.RowsAffected != 1 {
			return ErrWishNotOnWishlist
		}
		return syncWishMirror(tx, wishID)
	})
}

// SetWishOwner hands a wish from formerOwnerID, who manages none of its
// lists any more, to ownerID, on every list it is on. The wish's updated_at
// is left alone, so it keeps its place in lists sorted by it. It returns
// ErrWishNotFound when there is no enabled wish with that ID still owned by
// formerOwnerID, or when they have come to own or collaborate on one of its
// lists again: the caller's checks were made on what has since changed. The
// condition is part of the update, so nothing can change in between.
func SetWishOwner(wishID uuid.UUID, formerOwnerID uuid.UUID, ownerID uuid.UUID) error {
	record := Instance.Model(&models.Wish{}).
		Where("wishes.id = ? AND wishes.enabled = ? AND wishes.owner_id = ?", wishID, true, formerOwnerID).
		Where(`NOT EXISTS (SELECT 1 FROM wishlist_wishes
			JOIN wishlists ON wishlists.id = wishlist_wishes.wishlist_id AND wishlists.enabled = ? AND wishlists.deleted_at IS NULL
			WHERE wishlist_wishes.wish_id = wishes.id AND wishlist_wishes.deleted_at IS NULL
			AND (wishlists.owner_id = ? OR EXISTS (SELECT 1 FROM wishlist_collaborators
				JOIN users ON users.id = wishlist_collaborators.user_id AND users.enabled = ?
				WHERE wishlist_collaborators.wishlist_id = wishlists.id AND wishlist_collaborators.user_id = ?
				AND wishlist_collaborators.enabled = ? AND wishlist_collaborators.deleted_at IS NULL)))`, true, formerOwnerID, true, formerOwnerID, true).
		UpdateColumn("owner_id", ownerID)
	if record.Error != nil {
		return record.Error
	} else if record.RowsAffected != 1 {
		return ErrWishNotFound
	}
	return nil
}

// ClaimShare names the people on a claim of a wish who are to follow the
// wish's copy onto a claim of their own (see SplitWishOffWishlist), while the
// others stay on the claim.
type ClaimShare struct {
	ClaimID uuid.UUID
	UserIDs []uuid.UUID
}

// SplitWishOffWishlist puts split, a new wish, on wishlistID in place of the
// wish wishID, in the same category. The wish stays on its other lists.
// split carries the new wish's ID, owner and fields; its list and category
// are set here. It returns ErrWishNotFound when the wish is gone or no
// longer formerOwnerID's.
//
// The claims in claimIDs move from the wish onto split. For each share, the
// people it names leave that claim for a new claim of split with the same
// units and openness, organized by the claim's organizer if they are among
// them, or else by the longest-standing of them; when the organizer leaves,
// the longest-standing participant left takes over the original claim.
//
// The caller works out claimIDs and shares before this transaction, so a
// claim made, joined or left in between isn't seen the way it now is: a new
// claim, or a new participant, stays on the original, and a share whose
// people have all left is skipped. Whoever ends up on the original without
// being able to see it is released by the caller afterwards, as when a wish
// is taken off a list.
func SplitWishOffWishlist(wishID uuid.UUID, formerOwnerID uuid.UUID, wishlistID uuid.UUID, split models.Wish, claimIDs []uuid.UUID, shares []ClaimShare) (models.Wish, error) {
	err := Instance.Transaction(func(tx *gorm.DB) error {
		// The claims change too: be their only writer from the start.
		if err := lockWishClaims(tx, wishID); errors.Is(err, ErrClaimedWishNotFound) {
			return ErrWishNotOnWishlist
		} else if err != nil {
			return err
		}
		// The caller's checks were made on the wish as formerOwnerID's: it
		// must still be, and still be there.
		var count int64
		if err := tx.Model(&models.Wish{}).
			Where("wishes.id = ? AND wishes.enabled = ? AND wishes.owner_id = ?", wishID, true, formerOwnerID).
			Count(&count).Error; err != nil {
			return err
		} else if count != 1 {
			return ErrWishNotFound
		}

		var placement models.WishlistWish
		record := tx.
			Where("wishlist_wishes.wish_id = ? AND wishlist_wishes.wishlist_id = ?", wishID, wishlistID).
			Find(&placement)
		if record.Error != nil {
			return record.Error
		} else if record.RowsAffected != 1 {
			return ErrWishNotOnWishlist
		}

		split.WishlistID = wishlistID
		split.CategoryID = placement.CategoryID
		if err := tx.Create(&split).Error; err != nil {
			return err
		}
		splitPlacement := models.WishlistWish{WishlistID: wishlistID, WishID: split.ID, CategoryID: placement.CategoryID}
		splitPlacement.ID = uuid.New()
		if err := tx.Create(&splitPlacement).Error; err != nil {
			return err
		}

		if err := tx.Unscoped().Delete(&placement).Error; err != nil {
			return err
		}
		if err := syncWishMirror(tx, wishID); err != nil {
			return err
		}

		if len(claimIDs) > 0 {
			if err := tx.Model(&models.WishClaim{}).
				Where("wish_claims.id IN ? AND wish_claims.wish_id = ?", claimIDs, wishID).
				Update("wish_id", split.ID).Error; err != nil {
				return err
			}
		}
		for _, share := range shares {
			if err := splitClaimShare(tx, wishID, split.ID, share); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return models.Wish{}, err
	}
	return split, nil
}

// splitClaimShare moves the people of share off their live claim of wishID
// onto a new claim of splitID; see SplitWishOffWishlist.
func splitClaimShare(tx *gorm.DB, wishID uuid.UUID, splitID uuid.UUID, share ClaimShare) error {
	var claim models.WishClaim
	record := tx.
		Where("wish_claims.id = ? AND wish_claims.wish_id = ? AND wish_claims.state = ?", share.ClaimID, wishID, models.WishClaimActive).
		Limit(1).
		Find(&claim)
	if record.Error != nil {
		return record.Error
	} else if record.RowsAffected == 0 {
		return nil
	}

	var participants []models.WishClaimParticipant
	if err := tx.
		Where("wish_claim_participants.claim_id = ?", claim.ID).
		Order("wish_claim_participants.created_at, wish_claim_participants.id").
		Find(&participants).Error; err != nil {
		return err
	}
	inShare := map[uuid.UUID]bool{}
	for _, userID := range share.UserIDs {
		inShare[userID] = true
	}
	var leaving, staying []models.WishClaimParticipant
	for _, participant := range participants {
		if inShare[participant.UserID] {
			leaving = append(leaving, participant)
		} else {
			staying = append(staying, participant)
		}
	}
	if len(leaving) == 0 {
		return nil
	} else if len(staying) == 0 {
		// Everyone else has left since: the whole claim follows the copy.
		return tx.Model(&models.WishClaim{}).
			Where("wish_claims.id = ?", claim.ID).
			Update("wish_id", splitID).Error
	}

	organizer := leaving[0].UserID
	if inShare[claim.UserID] {
		organizer = claim.UserID
	}
	// The copy keeps the claim's plan, so the people moved onto it keep
	// planning the same gift.
	moved := models.WishClaim{
		WishID:     splitID,
		UserID:     organizer,
		Enabled:    true,
		Quantity:   claim.Quantity,
		State:      models.WishClaimActive,
		OpenToJoin: claim.OpenToJoin,
		Progress:   claim.Progress,
		Note:       claim.Note,
		WishlistID: claim.WishlistID,
	}
	if moved.Progress == "" {
		moved.Progress = models.WishClaimPlanned
	}
	moved.ID = uuid.New()
	if err := tx.Create(&moved).Error; err != nil {
		return err
	}
	for _, participant := range leaving {
		if err := tx.Unscoped().Delete(&participant).Error; err != nil {
			return err
		}
		// The same standing on the new claim as on the old one.
		follower := models.WishClaimParticipant{ClaimID: moved.ID, UserID: participant.UserID, Contribution: participant.Contribution}
		follower.ID = uuid.New()
		follower.CreatedAt = participant.CreatedAt
		if err := tx.Create(&follower).Error; err != nil {
			return err
		}
	}
	if inShare[claim.UserID] {
		return tx.Model(&models.WishClaim{}).
			Where("wish_claims.id = ?", claim.ID).
			Update("user_id", staying[0].UserID).Error
	}
	return nil
}

// syncWishMirror copies a wish's first placement into wishes.wishlist_id and
// wishes.category_id, which an older version reads. A wish with no
// placement left keeps its last values.
func syncWishMirror(tx *gorm.DB, wishID uuid.UUID) error {
	var first models.WishlistWish
	record := tx.
		Where("wishlist_wishes.wish_id = ?", wishID).
		Order("wishlist_wishes.created_at ASC").
		Limit(1).
		Find(&first)
	if record.Error != nil {
		return record.Error
	} else if record.RowsAffected != 1 {
		return nil
	}

	return tx.Model(&models.Wish{}).
		Where("wishes.id = ?", wishID).
		UpdateColumns(map[string]interface{}{"wishlist_id": first.WishlistID, "category_id": first.CategoryID}).Error
}

// Get wish by wish ID
func GetWishByWishID(wishID uuid.UUID) (*models.Wish, error) {
	var wish models.Wish

	wishRecord := Instance.
		Where("id = ? AND enabled = ?", wishID, true).
		Find(&wish)

	if wishRecord.Error != nil {
		return nil, wishRecord.Error
	} else if wishRecord.RowsAffected != 1 {
		return nil, nil
	}

	return &wish, nil
}

// UpdateWishInDB saves the wish's own fields and its category on the
// wishlist in Wish.WishlistID (see GetWishOnWishlist). The mirrored
// wishes.wishlist_id and wishes.category_id are left to syncWishMirror, so
// saving a wish read through its second wishlist doesn't point them there.
//
// The quantity is left alone too, as some of the wish may have been received
// since this copy was read, and the wish returned has the one stored.
// UpdateWishAndQuantityInDB changes it.
func UpdateWishInDB(wishOriginal models.Wish) (wish models.Wish, err error) {
	return saveWish(wishOriginal, false)
}

// UpdateWishAndQuantityInDB is UpdateWishInDB for a change of how many of the
// wish are wanted.
func UpdateWishAndQuantityInDB(wishOriginal models.Wish) (wish models.Wish, err error) {
	return saveWish(wishOriginal, true)
}

func saveWish(wishOriginal models.Wish, withQuantity bool) (wish models.Wish, err error) {
	wish = wishOriginal
	omitted := []string{"wishlist_id", "category_id", "claim_version", "received_at", "received_from_id"}
	if !withQuantity {
		omitted = append(omitted, "quantity")
	}

	err = Instance.Transaction(func(tx *gorm.DB) error {
		// claim_version belongs to the claim writes, which bump it while
		// holding the lock; a stale copy saved here would be harmless but
		// pointless. received_at belongs to ArchiveWishes and PutBackWish.
		if err := tx.Omit(omitted...).Save(&wish).Error; err != nil {
			return err
		}
		var stored models.Wish
		if err := tx.Select("wishes.id", "wishes.quantity").Where("wishes.id = ?", wish.ID).Limit(1).Find(&stored).Error; err != nil {
			return err
		}
		wish.Quantity = stored.Quantity
		// The copy saved may have been read before the wish was marked as
		// received, and mustn't put it back on its lists.
		if err := tx.Model(&models.Wish{}).
			Where("wishes.id = ? AND wishes.received_at IS NOT NULL", wish.ID).
			UpdateColumn("enabled", false).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.WishlistWish{}).
			Where("wishlist_wishes.wish_id = ? AND wishlist_wishes.wishlist_id = ?", wish.ID, wish.WishlistID).
			Update("category_id", wish.CategoryID).Error; err != nil {
			return err
		}
		return syncWishMirror(tx, wish.ID)
	})

	return wish, err
}

// GetWishIDsOnlyOnWishlist returns the IDs of the wishes on a wishlist,
// enabled or not, that no other live wishlist shows, so cleanup of per-wish
// files can't miss any and leaves those of shared wishes alone. Received
// wishes are left out: they outlive their wishlists, with their images.
func GetWishIDsOnlyOnWishlist(wishlistID uuid.UUID) ([]uuid.UUID, error) {
	var wishIDs []uuid.UUID
	err := Instance.
		Model(&models.WishlistWish{}).
		Where("wishlist_wishes.wishlist_id = ?", wishlistID).
		Where(`NOT EXISTS (SELECT 1 FROM wishlist_wishes others
			JOIN wishlists ON wishlists.id = others.wishlist_id AND wishlists.enabled = ? AND wishlists.deleted_at IS NULL
			WHERE others.wish_id = wishlist_wishes.wish_id AND others.wishlist_id <> ?)`, true, wishlistID).
		Where(`NOT EXISTS (SELECT 1 FROM wishes WHERE wishes.id = wishlist_wishes.wish_id
			AND wishes.enabled = ? AND wishes.received_at IS NOT NULL)`, false).
		Pluck("wishlist_wishes.wish_id", &wishIDs).Error
	return wishIDs, err
}

// GetClaimedWishIDsOnWishlists returns the wishes placed on any of the
// wishlists, deleted ones included, that have an active claim: those whose
// claimers a change to the lists' sharing can take out of sight.
func GetClaimedWishIDsOnWishlists(wishlistIDs []uuid.UUID) ([]uuid.UUID, error) {
	wishIDs := []uuid.UUID{}
	if len(wishlistIDs) == 0 {
		return wishIDs, nil
	}
	err := Instance.
		Model(&models.WishlistWish{}).
		Distinct("wishlist_wishes.wish_id").
		Where("wishlist_wishes.wishlist_id IN ?", wishlistIDs).
		Where(`EXISTS (SELECT 1 FROM wish_claims WHERE wish_claims.wish_id = wishlist_wishes.wish_id
			AND wish_claims.state = ? AND wish_claims.deleted_at IS NULL)`, models.WishClaimActive).
		Pluck("wishlist_wishes.wish_id", &wishIDs).Error
	return wishIDs, err
}

// GetWishesFromWishlist returns the enabled wishes on a wishlist as placed on
// it: each one's WishlistID and CategoryID are this wishlist's placement.
func GetWishesFromWishlist(WishlistID uuid.UUID) (bool, []models.Wish, error) {
	var wishes []models.Wish
	wishRecords := Instance.
		Order("wishes.created_at ASC").
		Joins("JOIN wishlist_wishes ON wishlist_wishes.wish_id = wishes.id").
		Where("wishes.enabled = ? AND wishlist_wishes.wishlist_id = ?", true, WishlistID).
		Joins("JOIN users ON users.id = wishes.owner_id").
		Where("users.enabled = ?", true).
		Find(&wishes)

	if wishRecords.Error != nil {
		return false, []models.Wish{}, wishRecords.Error
	} else if wishRecords.RowsAffected < 1 {
		return false, []models.Wish{}, nil
	}

	var placements []models.WishlistWish
	if err := Instance.
		Where("wishlist_wishes.wishlist_id = ?", WishlistID).
		Find(&placements).Error; err != nil {
		return false, []models.Wish{}, err
	}
	categories := make(map[uuid.UUID]*uuid.UUID, len(placements))
	for _, placement := range placements {
		categories[placement.WishID] = placement.CategoryID
	}
	for i := range wishes {
		wishes[i].WishlistID = WishlistID
		wishes[i].CategoryID = categories[wishes[i].ID]
	}

	return true, wishes, nil
}

// CreateWishInDB stores the wish and places it on Wish.WishlistID, with
// Wish.CategoryID as its category there.
func CreateWishInDB(wishDB models.Wish) (wish models.Wish, err error) {
	return CreateWishOnWishlists(wishDB, nil)
}

// CreateWishOnWishlists stores the wish, places it on Wish.WishlistID with
// Wish.CategoryID as its category there, and on each of otherWishlistIDs
// with no category. It all happens at once, so a wish is never left on only
// some of the lists it was created for.
func CreateWishOnWishlists(wishDB models.Wish, otherWishlistIDs []uuid.UUID) (wish models.Wish, err error) {
	err = Instance.Transaction(func(tx *gorm.DB) error {
		record := tx.Create(&wishDB)
		if record.Error != nil {
			return record.Error
		} else if record.RowsAffected != 1 {
			return errors.New("Wish not added to database.")
		}

		placements := []models.WishlistWish{{WishlistID: wishDB.WishlistID, WishID: wishDB.ID, CategoryID: wishDB.CategoryID}}
		for _, wishlistID := range otherWishlistIDs {
			placements = append(placements, models.WishlistWish{WishlistID: wishlistID, WishID: wishDB.ID})
		}
		for i := range placements {
			placements[i].ID = uuid.New()
			if err := tx.Create(&placements[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return models.Wish{}, err
	}

	return wishDB, nil
}

// EnsureWishPlacements places every wish on the list in wishes.wishlist_id
// that isn't on it yet: wishes from before a wish could be on several lists,
// and wishes an older version created after a downgrade. It also copies
// wishes.category_id onto that placement, which an older version may have
// changed. ON CONFLICT DO NOTHING lets two instances start at once.
func EnsureWishPlacements() error {
	var wishes []models.Wish
	err := Instance.
		Select("wishes.id", "wishes.wishlist_id", "wishes.category_id").
		Where("wishes.wishlist_id IS NOT NULL AND wishes.wishlist_id NOT IN (?, ?)", "", uuid.Nil.String()).
		Where("NOT EXISTS (SELECT 1 FROM wishlist_wishes WHERE wishlist_wishes.wish_id = wishes.id AND wishlist_wishes.wishlist_id = wishes.wishlist_id)").
		Find(&wishes).Error
	if err != nil {
		return err
	}

	placements := make([]models.WishlistWish, 0, len(wishes))
	for _, wish := range wishes {
		placement := models.WishlistWish{WishlistID: wish.WishlistID, WishID: wish.ID, CategoryID: wish.CategoryID}
		placement.ID = uuid.New()
		placements = append(placements, placement)
	}
	// In a multi-row insert, GORM writes DEFAULT for an uncategorized wish's
	// category_id when another row in the batch has one, and SQLite refuses
	// DEFAULT inside VALUES. One row per insert there leaves the column out
	// instead.
	batchSize := 500
	if Instance.Dialector.Name() == "sqlite" {
		batchSize = 1
	}
	if len(placements) > 0 {
		if err := Instance.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&placements, batchSize).Error; err != nil {
			return err
		}
	}

	return Instance.Exec(`UPDATE wishlist_wishes SET category_id = (
		SELECT wishes.category_id FROM wishes WHERE wishes.id = wishlist_wishes.wish_id
	) WHERE EXISTS (
		SELECT 1 FROM wishes WHERE wishes.id = wishlist_wishes.wish_id AND wishes.wishlist_id = wishlist_wishes.wishlist_id
	)`).Error
}

// isUniqueViolation recognises a broken unique index. GORM translates
// PostgreSQL's error, but not the modernc SQLite driver's.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	if translator, ok := Instance.Dialector.(gorm.ErrorTranslator); ok && errors.Is(translator.Translate(err), gorm.ErrDuplicatedKey) {
		return true
	}
	var sqliteErr *moderncsqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}

// ErrWishAlreadyClaimed means the wish has fewer unclaimed units left than
// the claim asks for. The error returned is a *UnitsUnavailableError, which
// says how many the claim could have.
var ErrWishAlreadyClaimed = errors.New("Wish is already claimed.")

// UnitsUnavailableError refuses a claim, or a bigger claim, for want of
// units: Available is the most the claim could cover. errors.Is matches it
// to ErrWishAlreadyClaimed.
type UnitsUnavailableError struct {
	Available int
}

func (e *UnitsUnavailableError) Error() string { return ErrWishAlreadyClaimed.Error() }

func (e *UnitsUnavailableError) Is(target error) bool { return target == ErrWishAlreadyClaimed }

// ErrNotWishClaimOrganizer means someone on a shared claim who doesn't
// organize it tried to change how many units it covers.
var ErrNotWishClaimOrganizer = errors.New("Only the organizer of a claim can change it.")

// ErrAlreadyOnWishClaim means the user is already on a live claim of the
// wish; they change that claim rather than add another.
var ErrAlreadyOnWishClaim = errors.New("You are already on a claim of this wish.")

// ErrWishClaimNotFound means the user is on no live claim of the wish.
var ErrWishClaimNotFound = errors.New("Failed to find a claim of yours on this wish.")

// ErrJoinedClaimNotFound means the claim to join isn't a live claim of the
// wish: it never was, or everyone on it has left since.
var ErrJoinedClaimNotFound = errors.New("Failed to find that claim on this wish.")

// ErrWishClaimNotOpen means the claim to join isn't open to others.
var ErrWishClaimNotOpen = errors.New("That claim isn't open to others.")

// ErrClaimedWishNotFound means the wish to claim doesn't exist.
var ErrClaimedWishNotFound = errors.New("Failed to find the wish to claim.")

// liveClaimCondition limits wish_claims to the claims that count: active,
// with someone on them whose account is enabled. Deleting an account takes
// the user off their claims (LeaveWishClaimsOfUser); this keeps a claim left
// behind by an older version from counting until MigrateWishClaims releases
// it at the next start. Its two arguments are models.WishClaimActive and
// true.
const liveClaimCondition = `wish_claims.state = ? AND EXISTS (SELECT 1 FROM wish_claim_participants
	JOIN users ON users.id = wish_claim_participants.user_id AND users.enabled = ?
	WHERE wish_claim_participants.claim_id = wish_claims.id AND wish_claim_participants.deleted_at IS NULL)`

// lockWishClaims makes a transaction the only writer of a wish's claims
// until it ends. A write is the one lock all three databases share: it takes
// the wish's row lock on Postgres and MySQL, and the database's write lock on
// SQLite, so a second claim waits here and then counts the first one's units.
// It must be the transaction's first statement: an SQLite transaction that
// has read already can't wait for the write lock, and a MySQL one would keep
// reading from the snapshot its first read took. A soft-deleted wish still
// locks, so its claims can be left.
func lockWishClaims(tx *gorm.DB, wishID uuid.UUID) error {
	record := tx.Unscoped().Model(&models.Wish{}).
		Where("wishes.id = ?", wishID).
		UpdateColumn("claim_version", gorm.Expr("claim_version + 1"))
	if record.Error != nil {
		return record.Error
	} else if record.RowsAffected != 1 {
		return ErrClaimedWishNotFound
	}
	return nil
}

// claimOfUser returns the live claim of a wish that the user is on, or nil.
func claimOfUser(tx *gorm.DB, wishID uuid.UUID, userID uuid.UUID) (*models.WishClaim, error) {
	var claim models.WishClaim
	record := tx.
		Joins("JOIN wish_claim_participants ON wish_claim_participants.claim_id = wish_claims.id AND wish_claim_participants.deleted_at IS NULL").
		Where("wish_claims.wish_id = ? AND wish_claims.state = ? AND wish_claim_participants.user_id = ?", wishID, models.WishClaimActive, userID).
		Limit(1).
		Find(&claim)
	if record.Error != nil {
		return nil, record.Error
	} else if record.RowsAffected == 0 {
		return nil, nil
	}
	return &claim, nil
}

// unclaimedUnits returns how many units of a wish live claims leave free. It
// is negative when the owner has lowered the quantity below what was claimed.
func unclaimedUnits(tx *gorm.DB, wishID uuid.UUID) (int, error) {
	var wish models.Wish
	if err := tx.Select("wishes.quantity").Where("wishes.id = ?", wishID).Take(&wish).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, ErrClaimedWishNotFound
	} else if err != nil {
		return 0, err
	}

	var claimed []int64
	if err := tx.Model(&models.WishClaim{}).
		Where("wish_claims.wish_id = ?", wishID).
		Where(liveClaimCondition, models.WishClaimActive, true).
		Pluck("COALESCE(SUM(wish_claims.quantity), 0)", &claimed).Error; err != nil {
		return 0, err
	}
	units := max(wish.Quantity, 1)
	for _, sum := range claimed {
		units -= int(sum)
	}
	return units, nil
}

// UnclaimedUnitsOfWish is unclaimedUnits outside a transaction, for showing
// whether a wish can be claimed.
func UnclaimedUnitsOfWish(wishID uuid.UUID) (int, error) {
	return unclaimedUnits(Instance, wishID)
}

// CreateWishClaimInDB stores a claim of Quantity units (at least 1) with its
// UserID as the organizer and only participant. It refuses with
// ErrClaimedWishNotFound when the wish is no longer on any list, with
// ErrAlreadyOnWishClaim when the user is on a live claim of the wish already,
// and with ErrWishAlreadyClaimed when too few units are left. All are
// checked under lockWishClaims, so two claims sent at once can't both take
// the last unit.
func CreateWishClaimInDB(wishClaimDB models.WishClaim, contribution *float64) (models.WishClaim, error) {
	wishClaimDB.Quantity = max(wishClaimDB.Quantity, 1)
	wishClaimDB.State = models.WishClaimActive
	wishClaimDB.Enabled = true

	err := Instance.Transaction(func(tx *gorm.DB) error {
		if err := lockWishClaims(tx, wishClaimDB.WishID); err != nil {
			return err
		}
		// The wish may have been deleted, or marked as received, since the
		// caller found it on a list.
		var live int64
		if err := tx.Model(&models.Wish{}).
			Where("wishes.id = ? AND wishes.enabled = ?", wishClaimDB.WishID, true).
			Count(&live).Error; err != nil {
			return err
		} else if live == 0 {
			return ErrClaimedWishNotFound
		}
		if existing, err := claimOfUser(tx, wishClaimDB.WishID, wishClaimDB.UserID); err != nil {
			return err
		} else if existing != nil {
			return ErrAlreadyOnWishClaim
		}
		if left, err := unclaimedUnits(tx, wishClaimDB.WishID); err != nil {
			return err
		} else if wishClaimDB.Quantity > left {
			return &UnitsUnavailableError{Available: max(left, 0)}
		}

		record := tx.Create(&wishClaimDB)
		if record.Error != nil {
			return record.Error
		} else if record.RowsAffected != 1 {
			return errors.New("WishClaim not added to database.")
		}
		participant := models.WishClaimParticipant{ClaimID: wishClaimDB.ID, UserID: wishClaimDB.UserID, Contribution: contribution}
		participant.ID = uuid.New()
		if err := tx.Create(&participant).Error; err != nil {
			return err
		}
		return settleOldClaims(tx, wishClaimDB.WishID, wishClaimDB.UserID)
	})
	if err != nil {
		return models.WishClaim{}, err
	}
	return wishClaimDB, nil
}

// UpdateWishClaim changes the user's live claim of a wish: how many units it
// covers when quantity is given, and whether others may join it when
// openToJoin is. Only its organizer may change either. Fewer units are always
// allowed, even on a wish whose owner has since lowered its quantity; more
// are refused with a *UnitsUnavailableError when too few are left.
func UpdateWishClaim(wishID uuid.UUID, userID uuid.UUID, quantity *int, openToJoin *bool) error {
	return Instance.Transaction(func(tx *gorm.DB) error {
		if err := lockWishClaims(tx, wishID); errors.Is(err, ErrClaimedWishNotFound) {
			return ErrWishClaimNotFound
		} else if err != nil {
			return err
		}
		claim, err := claimOfUser(tx, wishID, userID)
		if err != nil {
			return err
		} else if claim == nil {
			return ErrWishClaimNotFound
		} else if claim.UserID != userID {
			return ErrNotWishClaimOrganizer
		}

		changes := map[string]interface{}{}
		if quantity != nil {
			units, err := claimUnitsChange(tx, wishID, *claim, *quantity)
			if err != nil {
				return err
			}
			changes["quantity"] = units
		}
		if openToJoin != nil {
			changes["open_to_join"] = *openToJoin
		}
		if len(changes) == 0 {
			return nil
		}
		return tx.Model(&models.WishClaim{}).
			Where("wish_claims.id = ?", claim.ID).
			Updates(changes).Error
	})
}

// JoinWishClaim puts the user on a live claim of a wish that its organizer
// has opened to others. The claim's units don't change: everyone on it
// shares them. It refuses with ErrAlreadyOnWishClaim when the user is on a
// live claim of the wish already (this one or another), with
// ErrJoinedClaimNotFound when claimID isn't a live claim of the wish, and
// with ErrWishClaimNotOpen when it is closed. Whether the user may claim the
// wish at all is for the caller to check.
func JoinWishClaim(wishID uuid.UUID, claimID uuid.UUID, userID uuid.UUID, contribution *float64) error {
	return Instance.Transaction(func(tx *gorm.DB) error {
		if err := lockWishClaims(tx, wishID); errors.Is(err, ErrClaimedWishNotFound) {
			return ErrJoinedClaimNotFound
		} else if err != nil {
			return err
		}
		if existing, err := claimOfUser(tx, wishID, userID); err != nil {
			return err
		} else if existing != nil {
			return ErrAlreadyOnWishClaim
		}

		var claim models.WishClaim
		record := tx.
			Where("wish_claims.id = ? AND wish_claims.wish_id = ?", claimID, wishID).
			Where(liveClaimCondition, models.WishClaimActive, true).
			Limit(1).
			Find(&claim)
		if record.Error != nil {
			return record.Error
		} else if record.RowsAffected == 0 {
			return ErrJoinedClaimNotFound
		} else if !claim.OpenToJoin {
			return ErrWishClaimNotOpen
		}

		participant := models.WishClaimParticipant{ClaimID: claim.ID, UserID: userID, Contribution: contribution}
		participant.ID = uuid.New()
		if err := tx.Create(&participant).Error; err != nil {
			return err
		}
		return settleOldClaims(tx, wishID, userID)
	})
}

// GetWishClaimFromWish returns the live claims of a wish, oldest first, each
// with its participants whose accounts are enabled, longest-standing first.
// It returns an empty slice without error when there are none.
func GetWishClaimFromWish(wishID uuid.UUID) ([]models.WishClaimObject, error) {
	var claims []models.WishClaim
	if err := Instance.
		Where("wish_claims.wish_id = ?", wishID).
		Where(liveClaimCondition, models.WishClaimActive, true).
		Order("wish_claims.created_at, wish_claims.id").
		Find(&claims).Error; err != nil {
		return []models.WishClaimObject{}, err
	} else if len(claims) == 0 {
		return []models.WishClaimObject{}, nil
	}

	claimIDs := make([]uuid.UUID, 0, len(claims))
	for _, claim := range claims {
		claimIDs = append(claimIDs, claim.ID)
	}
	people, err := peopleOnClaims(claimIDs)
	if err != nil {
		return []models.WishClaimObject{}, err
	}

	claimObjects := make([]models.WishClaimObject, 0, len(claims))
	for _, claim := range claims {
		// The last participant may have left since the claims were read.
		if len(people[claim.ID]) > 0 {
			claimObjects = append(claimObjects, wishClaimObject(claim, people[claim.ID]))
		}
	}
	return claimObjects, nil
}

// peopleOnClaims returns the participants of each claim whose accounts are
// enabled, longest-standing first, without those who dismissed an archived
// one.
func peopleOnClaims(claimIDs []uuid.UUID) (map[uuid.UUID][]models.UserMinimal, error) {
	var participants []models.WishClaimParticipant
	if err := Instance.
		Joins("JOIN users ON users.id = wish_claim_participants.user_id AND users.enabled = ?", true).
		Where("wish_claim_participants.claim_id IN ? AND wish_claim_participants.dismissed_at IS NULL", claimIDs).
		Order("wish_claim_participants.created_at, wish_claim_participants.id").
		Find(&participants).Error; err != nil {
		return nil, err
	}

	people := map[uuid.UUID][]models.UserMinimal{}
	for _, participant := range participants {
		user, err := GetUserInformation(participant.UserID)
		if err != nil {
			return nil, err
		}
		profile := UserProfile(user)
		people[participant.ClaimID] = append(people[participant.ClaimID], models.UserMinimal{
			GormModel: profile.GormModel,
			FirstName: profile.FirstName,
			LastName:  profile.LastName,
		})
	}
	return people, nil
}

// wishClaimObject is a claim with the people on it, of whom there is at least
// one.
func wishClaimObject(claim models.WishClaim, people []models.UserMinimal) models.WishClaimObject {
	organizer := people[0]
	for _, person := range people {
		if person.ID == claim.UserID {
			organizer = person
		}
	}
	return models.WishClaimObject{
		GormModel:    claim.GormModel,
		Wish:         claim.WishID,
		User:         organizer,
		Participants: people,
		Quantity:     claim.Quantity,
		Enabled:      claim.Enabled,
		OpenToJoin:   claim.OpenToJoin,
		Since:        claim.Since(),
	}
}

// LeaveWishClaim takes a user off their live claim of a wish. The claim is
// released when nobody is left on it; when the organizer leaves, the
// longest-standing participant left takes over.
func LeaveWishClaim(wishID uuid.UUID, userID uuid.UUID) error {
	return Instance.Transaction(func(tx *gorm.DB) error {
		if err := lockWishClaims(tx, wishID); errors.Is(err, ErrClaimedWishNotFound) {
			return ErrWishClaimNotFound
		} else if err != nil {
			return err
		}
		claim, err := claimOfUser(tx, wishID, userID)
		if err != nil {
			return err
		} else if claim == nil {
			return ErrWishClaimNotFound
		}
		return takeOffClaim(tx, *claim, userID)
	})
}

// takeOffClaim takes a user off a claim they are on, live or archived. See
// LeaveWishClaim. Call it inside a transaction that holds lockWishClaims.
func takeOffClaim(tx *gorm.DB, claim models.WishClaim, userID uuid.UUID) error {
	if err := tx.Unscoped().
		Where("wish_claim_participants.claim_id = ? AND wish_claim_participants.user_id = ?", claim.ID, userID).
		Delete(&models.WishClaimParticipant{}).Error; err != nil {
		return err
	}

	var next models.WishClaimParticipant
	record := tx.
		Where("wish_claim_participants.claim_id = ?", claim.ID).
		Order("wish_claim_participants.created_at, wish_claim_participants.id").
		Limit(1).
		Find(&next)
	if record.Error != nil {
		return record.Error
	} else if record.RowsAffected == 0 {
		return tx.Model(&models.WishClaim{}).
			Where("wish_claims.id = ?", claim.ID).
			Updates(map[string]interface{}{"state": models.WishClaimReleased, "enabled": false}).Error
	} else if claim.UserID == userID {
		return tx.Model(&models.WishClaim{}).
			Where("wish_claims.id = ?", claim.ID).
			Update("user_id", next.UserID).Error
	}
	return nil
}

// LeaveWishClaimsOfUser takes a user whose account is deleted off all their
// claims, so the units they held can be claimed again, and off their
// archived ones, so they leave the others' history.
func LeaveWishClaimsOfUser(userID uuid.UUID) error {
	var wishIDs []uuid.UUID
	if err := Instance.Model(&models.WishClaim{}).
		Joins("JOIN wish_claim_participants ON wish_claim_participants.claim_id = wish_claims.id AND wish_claim_participants.deleted_at IS NULL").
		Where("wish_claims.state = ? AND wish_claim_participants.user_id = ?", models.WishClaimActive, userID).
		Pluck("wish_claims.wish_id", &wishIDs).Error; err != nil {
		return err
	}
	for _, wishID := range wishIDs {
		if err := LeaveWishClaim(wishID, userID); err != nil && !errors.Is(err, ErrWishClaimNotFound) {
			return err
		}
	}

	return leaveArchivedClaims(userID)
}

// MigrateWishClaims brings wish_claims up to claims of several units and
// people. It runs at every start, like EnsureWishPlacements, because an
// older version run against the database since may have changed claims the
// old way:
//   - it drops idx_wish_claims_one_live, which allowed one live claim per
//     wish; a wish may now want several units;
//   - it releases the claims an older version released by clearing enabled
//     alone;
//   - it puts the claimer on every active claim that has nobody on it, which
//     is every claim from before participants and any an older version made;
//   - it takes users whose accounts are deleted off their claims, as deleting
//     an account now does.
func MigrateWishClaims() error {
	if Instance.Migrator().HasIndex(&models.WishClaim{}, "idx_wish_claims_one_live") {
		if err := Instance.Migrator().DropIndex(&models.WishClaim{}, "idx_wish_claims_one_live"); err != nil {
			return err
		}
	}

	if err := Instance.Model(&models.WishClaim{}).
		Where("wish_claims.enabled = ? AND wish_claims.state = ?", false, models.WishClaimActive).
		Update("state", models.WishClaimReleased).Error; err != nil {
		return err
	}

	var unattended []models.WishClaim
	if err := Instance.
		Select("wish_claims.id", "wish_claims.user_id").
		Where("wish_claims.state = ?", models.WishClaimActive).
		Where("NOT EXISTS (SELECT 1 FROM wish_claim_participants WHERE wish_claim_participants.claim_id = wish_claims.id AND wish_claim_participants.deleted_at IS NULL)").
		Find(&unattended).Error; err != nil {
		return err
	}
	participants := make([]models.WishClaimParticipant, 0, len(unattended))
	for _, claim := range unattended {
		participant := models.WishClaimParticipant{ClaimID: claim.ID, UserID: claim.UserID}
		participant.ID = uuid.New()
		participants = append(participants, participant)
	}
	if len(participants) > 0 {
		if err := Instance.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&participants, 500).Error; err != nil {
			return err
		}
	}

	var departed []struct {
		WishID uuid.UUID
		UserID uuid.UUID
	}
	if err := Instance.Model(&models.WishClaim{}).
		Select("wish_claims.wish_id, wish_claim_participants.user_id").
		Joins("JOIN wish_claim_participants ON wish_claim_participants.claim_id = wish_claims.id AND wish_claim_participants.deleted_at IS NULL").
		Joins("JOIN users ON users.id = wish_claim_participants.user_id").
		Where("wish_claims.state = ? AND users.enabled = ?", models.WishClaimActive, false).
		Find(&departed).Error; err != nil {
		return err
	}
	for _, gone := range departed {
		if err := LeaveWishClaim(gone.WishID, gone.UserID); err != nil && !errors.Is(err, ErrWishClaimNotFound) {
			return err
		}
	}
	return nil
}
