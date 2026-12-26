package database

import (
	"bytes"
	"errors"
	"slices"
	"time"

	"aunefyren/poenskelisten/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ErrArchivedClaimNotFound means the user is on no archived claim with that
// ID.
var ErrArchivedClaimNotFound = errors.New("Failed to find that gift among yours.")

// ErrReceivedWishNotFound means there is no received wish with that ID.
var ErrReceivedWishNotFound = errors.New("received wish not found")

// ArchiveWishes ends the live claims of wishes once their occasion is over
// (#180). Those in got are received: they leave every list for the "Received
// gifts" page. Those in stillWant stay where they are and can be claimed
// again. All of it is saved or none, and ErrWishNotFound is returned when any
// of them isn't an enabled wish.
//
// It does the same to a wish whether or not anyone claimed it, so nothing
// about claims reaches whoever asked. buyers, who was on the claims of each
// wish in stillWant, is only for telling those people.
func ArchiveWishes(got []uuid.UUID, stillWant []uuid.UUID) (buyers map[uuid.UUID][]uuid.UUID, err error) {
	reasons := make(map[uuid.UUID]string, len(got)+len(stillWant))
	for _, wishID := range stillWant {
		reasons[wishID] = models.WishClaimWishWantedAgain
	}
	for _, wishID := range got {
		reasons[wishID] = models.WishClaimWishReceived
	}
	// Locked in one order, so two calls about the same wishes can't each hold
	// one the other waits for.
	wishIDs := make([]uuid.UUID, 0, len(reasons))
	for wishID := range reasons {
		wishIDs = append(wishIDs, wishID)
	}
	slices.SortFunc(wishIDs, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })

	now := time.Now()
	buyers = make(map[uuid.UUID][]uuid.UUID, len(stillWant))
	err = Instance.Transaction(func(tx *gorm.DB) error {
		for _, wishID := range wishIDs {
			if err := lockWishClaims(tx, wishID); errors.Is(err, ErrClaimedWishNotFound) {
				return ErrWishNotFound
			} else if err != nil {
				return err
			}
			onClaims, err := archiveWish(tx, wishID, reasons[wishID], now)
			if err != nil {
				return err
			}
			if reasons[wishID] == models.WishClaimWishWantedAgain {
				buyers[wishID] = onClaims
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return buyers, nil
}

// archiveWish archives the live claims of a wish for reason, and takes the
// wish off its lists when it was received. It returns who was on the claims.
// Call it inside a transaction that holds lockWishClaims.
func archiveWish(tx *gorm.DB, wishID uuid.UUID, reason string, now time.Time) ([]uuid.UUID, error) {
	var wish models.Wish
	record := tx.
		Select("wishes.id", "wishes.name", "wishes.price").
		Where("wishes.id = ? AND wishes.enabled = ?", wishID, true).
		Limit(1).
		Find(&wish)
	if record.Error != nil {
		return nil, record.Error
	} else if record.RowsAffected == 0 {
		return nil, ErrWishNotFound
	}

	var onClaims []uuid.UUID
	if err := tx.Model(&models.WishClaimParticipant{}).
		Joins("JOIN wish_claims ON wish_claims.id = wish_claim_participants.claim_id AND wish_claims.deleted_at IS NULL").
		Joins("JOIN users ON users.id = wish_claim_participants.user_id AND users.enabled = ?", true).
		Where("wish_claims.wish_id = ? AND wish_claims.state = ?", wishID, models.WishClaimActive).
		Order("wish_claim_participants.created_at, wish_claim_participants.id").
		Pluck("wish_claim_participants.user_id", &onClaims).Error; err != nil {
		return nil, err
	}

	if err := tx.Model(&models.WishClaim{}).
		Where("wish_claims.wish_id = ? AND wish_claims.state = ?", wishID, models.WishClaimActive).
		Updates(map[string]interface{}{
			"state":          models.WishClaimArchived,
			"enabled":        false,
			"archived_at":    now,
			"archive_reason": reason,
			"wish_name":      wish.Name,
			"wish_price":     wish.Price,
		}).Error; err != nil {
		return nil, err
	}

	if reason != models.WishClaimWishReceived {
		return onClaims, nil
	}
	return onClaims, tx.Model(&models.Wish{}).
		Where("wishes.id = ?", wishID).
		UpdateColumns(map[string]interface{}{"enabled": false, "received_at": now}).Error
}

// receivedCondition limits wishes to the received ones. Its argument is
// false.
const receivedCondition = "wishes.enabled = ? AND wishes.received_at IS NOT NULL"

// PutBackWish puts a received wish back on the wishlists it was on, and on
// wishlistID too when that is given. With restoreClaims, the claims that
// marking it as received archived are live again, each with its plan as it
// was, except those everyone has left since.
func PutBackWish(wishID uuid.UUID, restoreClaims bool, wishlistID *uuid.UUID) error {
	return Instance.Transaction(func(tx *gorm.DB) error {
		if err := lockWishClaims(tx, wishID); errors.Is(err, ErrClaimedWishNotFound) {
			return ErrReceivedWishNotFound
		} else if err != nil {
			return err
		}

		var wish models.Wish
		record := tx.
			Select("wishes.id").
			Where("wishes.id = ?", wishID).
			Where(receivedCondition, false).
			Limit(1).
			Find(&wish)
		if record.Error != nil {
			return record.Error
		} else if record.RowsAffected == 0 {
			return ErrReceivedWishNotFound
		}

		// A wish can have been received before, so only the claims archived
		// at the very moment it last was are restored. Nobody could claim it
		// since, so their units are still free.
		if restoreClaims {
			if err := tx.Model(&models.WishClaim{}).
				Where("wish_claims.wish_id = ? AND wish_claims.state = ? AND wish_claims.archive_reason = ?", wishID, models.WishClaimArchived, models.WishClaimWishReceived).
				Where("wish_claims.archived_at = (SELECT wishes.received_at FROM wishes WHERE wishes.id = ?)", wishID).
				Updates(map[string]interface{}{
					"state":          models.WishClaimActive,
					"enabled":        true,
					"archived_at":    nil,
					"archive_reason": "",
					"wish_name":      "",
					"wish_price":     nil,
				}).Error; err != nil {
				return err
			}
		}

		if wishlistID != nil {
			placement := models.WishlistWish{WishlistID: *wishlistID, WishID: wishID}
			placement.ID = uuid.New()
			if err := tx.Create(&placement).Error; isUniqueViolation(err) {
				return ErrWishAlreadyOnWishlist
			} else if err != nil {
				return err
			}
		}
		return tx.Model(&models.Wish{}).
			Where("wishes.id = ?", wishID).
			UpdateColumns(map[string]interface{}{"enabled": true, "received_at": nil}).Error
	})
}

// DeleteReceivedWish takes a received wish off the "Received gifts" page,
// which leaves it a deleted wish like any other. The history of whoever gave
// it doesn't change.
func DeleteReceivedWish(wishID uuid.UUID) error {
	record := Instance.Model(&models.Wish{}).
		Where("wishes.id = ?", wishID).
		Where(receivedCondition, false).
		UpdateColumn("received_at", nil)
	if record.Error != nil {
		return record.Error
	} else if record.RowsAffected != 1 {
		return ErrReceivedWishNotFound
	}
	return nil
}

// GetReceivedWish returns a received wish, or ErrReceivedWishNotFound.
func GetReceivedWish(wishID uuid.UUID) (models.Wish, error) {
	var wish models.Wish
	record := Instance.
		Where("wishes.id = ?", wishID).
		Where(receivedCondition, false).
		Limit(1).
		Find(&wish)
	if record.Error != nil {
		return models.Wish{}, record.Error
	} else if record.RowsAffected == 0 {
		return models.Wish{}, ErrReceivedWishNotFound
	}
	return wish, nil
}

// GetReceivedWishes returns the received wishes that are the user's own or
// were on a live wishlist the user owns or collaborates on, latest first.
func GetReceivedWishes(userID uuid.UUID) ([]models.Wish, error) {
	wishes := []models.Wish{}
	err := Instance.
		Where(receivedCondition, false).
		Where("(wishes.owner_id = ? OR wishes.id IN (?))", userID, managedPlacements(userID).Select("wishlist_wishes.wish_id")).
		Order("wishes.received_at DESC, wishes.id").
		Find(&wishes).Error
	return wishes, err
}

// GetWishlistsOfReceivedWish returns the live wishlists a wish was on when it
// was received, in the order it was placed on them. GetWishlistsByWishID
// returns none, as the wish is disabled.
func GetWishlistsOfReceivedWish(wishID uuid.UUID) ([]models.Wishlist, error) {
	wishlists := []models.Wishlist{}
	err := Instance.
		Joins("JOIN wishlist_wishes ON wishlist_wishes.wishlist_id = wishlists.id").
		Where("wishlists.enabled = ? AND wishlist_wishes.wish_id = ?", true, wishID).
		Order("wishlist_wishes.created_at ASC").
		Find(&wishlists).Error
	return wishlists, err
}

// GetArchivedClaimsOfUser returns the archived claims the user is on, latest
// first.
func GetArchivedClaimsOfUser(userID uuid.UUID) ([]models.WishClaim, error) {
	claims := []models.WishClaim{}
	err := Instance.
		Joins("JOIN wish_claim_participants ON wish_claim_participants.claim_id = wish_claims.id AND wish_claim_participants.deleted_at IS NULL").
		Where("wish_claims.state = ? AND wish_claim_participants.user_id = ?", models.WishClaimArchived, userID).
		Order("wish_claims.archived_at DESC, wish_claims.id").
		Find(&claims).Error
	return claims, err
}

// GetWishClaimObjects returns claims with the people on them whose accounts
// are enabled, by claim ID, leaving out claims without any.
func GetWishClaimObjects(claims []models.WishClaim) (map[uuid.UUID]models.WishClaimObject, error) {
	objects := make(map[uuid.UUID]models.WishClaimObject, len(claims))
	if len(claims) == 0 {
		return objects, nil
	}
	claimIDs := make([]uuid.UUID, 0, len(claims))
	for _, claim := range claims {
		claimIDs = append(claimIDs, claim.ID)
	}
	people, err := peopleOnClaims(claimIDs)
	if err != nil {
		return nil, err
	}
	for _, claim := range claims {
		if len(people[claim.ID]) > 0 {
			objects[claim.ID] = wishClaimObject(claim, people[claim.ID])
		}
	}
	return objects, nil
}

// GetOwnerIDOfWish returns who owns a wish, whether or not it is still on any
// list.
func GetOwnerIDOfWish(wishID uuid.UUID) (uuid.UUID, error) {
	var wish models.Wish
	record := Instance.
		Select("wishes.id", "wishes.owner_id").
		Where("wishes.id = ?", wishID).
		Limit(1).
		Find(&wish)
	if record.Error != nil {
		return uuid.Nil, record.Error
	} else if record.RowsAffected == 0 {
		return uuid.Nil, ErrWishNotFound
	}
	return wish.OwnerID, nil
}

// ConfirmClaimGiven records that the people on an archived claim gave the
// gift, for one whose progress left that open.
func ConfirmClaimGiven(claimID uuid.UUID, userID uuid.UUID) error {
	return changeArchivedClaim(claimID, userID, func(tx *gorm.DB, claim models.WishClaim) error {
		return tx.Model(&models.WishClaim{}).
			Where("wish_claims.id = ?", claim.ID).
			Update("progress", models.WishClaimGiven).Error
	})
}

// LeaveArchivedClaim takes an archived claim off the user's "My claims" page.
// Anyone else on it keeps it.
func LeaveArchivedClaim(claimID uuid.UUID, userID uuid.UUID) error {
	return changeArchivedClaim(claimID, userID, func(tx *gorm.DB, claim models.WishClaim) error {
		return takeOffClaim(tx, claim, userID)
	})
}

// changeArchivedClaim runs change on an archived claim the user is on, under
// its wish's claim lock, so the wish isn't put back halfway through. It
// returns ErrArchivedClaimNotFound when they are on no such claim.
func changeArchivedClaim(claimID uuid.UUID, userID uuid.UUID, change func(tx *gorm.DB, claim models.WishClaim) error) error {
	find := func(tx *gorm.DB) (models.WishClaim, error) {
		var claim models.WishClaim
		record := tx.
			Joins("JOIN wish_claim_participants ON wish_claim_participants.claim_id = wish_claims.id AND wish_claim_participants.deleted_at IS NULL").
			Where("wish_claims.id = ? AND wish_claims.state = ? AND wish_claim_participants.user_id = ?", claimID, models.WishClaimArchived, userID).
			Limit(1).
			Find(&claim)
		if record.Error == nil && record.RowsAffected == 0 {
			return claim, ErrArchivedClaimNotFound
		}
		return claim, record.Error
	}

	// Read first, as the lock is on the wish and has to be the transaction's
	// first statement.
	claim, err := find(Instance)
	if err != nil {
		return err
	}
	return Instance.Transaction(func(tx *gorm.DB) error {
		if err := lockWishClaims(tx, claim.WishID); err != nil {
			return err
		}
		claim, err := find(tx)
		if err != nil {
			return err
		}
		return change(tx, claim)
	})
}
