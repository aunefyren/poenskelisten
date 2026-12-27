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

// ErrReceivedQuantity means a wish isn't wanted in the quantity that was to
// be marked as received.
var ErrReceivedQuantity = errors.New("not that many of the wish are wanted")

// ReceivedWish is a wish to mark as received. OnOccasion are its live claims
// whose people were buying it for an occasion that has been; any other is
// archived as received early (see models.WishClaimWishReceivedEarly). Quantity
// is 0 when all of the wish was received; otherwise it is fewer than are
// wanted, and PartID the ID of the received wish to make for them.
type ReceivedWish struct {
	WishID     uuid.UUID
	OnOccasion []uuid.UUID
	Quantity   int
	PartID     uuid.UUID
}

// EndedClaims is who to tell that their claims ended, by wish ID: those on
// the claims of a wish that can be claimed again, and of one received early.
// It leaves out whoever had said they gave the gift.
type EndedClaims struct {
	WantedAgain   map[uuid.UUID][]uuid.UUID
	ReceivedEarly map[uuid.UUID][]uuid.UUID
}

// ArchiveWishes ends the live claims of wishes once their occasion is over
// (#180). Those in got are received: they leave every list for the "Received
// gifts" page. Those in stillWant stay where they are and can be claimed
// again, and so does what is left of a wish received in part. All of it is
// saved or none: ErrWishNotFound is returned when any of them isn't an
// enabled wish, and ErrReceivedQuantity when a part isn't fewer than wanted.
//
// It does the same to a wish whether or not anyone claimed it, so nothing
// about claims reaches whoever asked. What it returns is only for telling the
// people on the claims.
func ArchiveWishes(got []ReceivedWish, stillWant []uuid.UUID) (EndedClaims, error) {
	received := make(map[uuid.UUID]ReceivedWish, len(got))
	wishIDs := slices.Clone(stillWant)
	for _, entry := range got {
		received[entry.WishID] = entry
		wishIDs = append(wishIDs, entry.WishID)
	}

	now := time.Now()
	ended := EndedClaims{WantedAgain: map[uuid.UUID][]uuid.UUID{}, ReceivedEarly: map[uuid.UUID][]uuid.UUID{}}
	err := Instance.Transaction(func(tx *gorm.DB) error {
		if err := lockWishes(tx, wishIDs); err != nil {
			return err
		}
		for _, wishID := range wishIDs {
			entry, isReceived := received[wishID]
			reason, tell := models.WishClaimWishWantedAgain, ended.WantedAgain
			if isReceived && entry.Quantity > 0 {
				reason = models.WishClaimWishReceivedInPart
			} else if isReceived {
				reason, tell = models.WishClaimWishReceivedEarly, ended.ReceivedEarly
			}
			people, err := archiveClaims(tx, wishID, reason, entry.OnOccasion, now)
			if err != nil {
				return err
			}
			tell[wishID] = people
			if !isReceived {
				continue
			} else if entry.Quantity > 0 {
				err = splitReceivedPart(tx, entry, now)
			} else {
				err = tx.Model(&models.Wish{}).
					Where("wishes.id = ?", wishID).
					UpdateColumns(map[string]interface{}{"enabled": false, "received_at": now}).Error
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return EndedClaims{}, err
	}
	return ended, nil
}

// lockWishes runs lockWishClaims for several wishes, in one order, so two
// transactions about the same wishes can't each hold one the other waits for.
func lockWishes(tx *gorm.DB, wishIDs []uuid.UUID) error {
	sorted := slices.Clone(wishIDs)
	slices.SortFunc(sorted, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	for _, wishID := range sorted {
		if err := lockWishClaims(tx, wishID); errors.Is(err, ErrClaimedWishNotFound) {
			return ErrWishNotFound
		} else if err != nil {
			return err
		}
	}
	return nil
}

// splitReceivedPart makes a received wish of some of a wish, placed on the
// same lists, and leaves the rest wanted. Call it inside a transaction that
// holds lockWishClaims.
func splitReceivedPart(tx *gorm.DB, received ReceivedWish, now time.Time) error {
	var wish models.Wish
	if err := tx.Where("wishes.id = ?", received.WishID).Take(&wish).Error; err != nil {
		return err
	} else if received.Quantity >= wish.Quantity {
		return ErrReceivedQuantity
	}
	if err := tx.Model(&models.Wish{}).
		Where("wishes.id = ?", wish.ID).
		UpdateColumn("quantity", wish.Quantity-received.Quantity).Error; err != nil {
		return err
	}

	part := wish
	part.GormModel = models.GormModel{ID: received.PartID, CreatedAt: wish.CreatedAt, UpdatedAt: wish.UpdatedAt}
	part.Quantity = received.Quantity
	part.ClaimVersion = 0
	part.ReceivedFromID = &wish.ID
	if err := tx.Create(&part).Error; err != nil {
		return err
	}
	// Set apart from the insert, which would take false for left out.
	if err := tx.Model(&models.Wish{}).
		Where("wishes.id = ?", part.ID).
		UpdateColumns(map[string]interface{}{"enabled": false, "received_at": now}).Error; err != nil {
		return err
	}

	var placements []models.WishlistWish
	if err := tx.Where("wishlist_wishes.wish_id = ?", wish.ID).Find(&placements).Error; err != nil {
		return err
	}
	for _, placement := range placements {
		copied := models.WishlistWish{WishlistID: placement.WishlistID, WishID: part.ID, CategoryID: placement.CategoryID}
		copied.ID = uuid.New()
		copied.CreatedAt = placement.CreatedAt
		if err := tx.Create(&copied).Error; err != nil {
			return err
		}
	}
	return nil
}

// ReturnReceivedPart puts a part of a wish back by adding it to the wish it
// was split from, up to maxQuantity, and drops the part. When that wish has
// been received too, the two change places instead: the wish is back on its
// lists, wanted as many times as the part was, and the part stands for what
// is still received. Putting that back later adds it to the wish.
//
// tell is who should be told the wish can be claimed again: those whose claims
// ended when it was received. ErrWishNotFound is returned when the wish was
// deleted.
func ReturnReceivedPart(partID uuid.UUID, wishID uuid.UUID, maxQuantity int) (tell []uuid.UUID, err error) {
	err = Instance.Transaction(func(tx *gorm.DB) error {
		if err := lockWishes(tx, []uuid.UUID{partID, wishID}); err != nil {
			return err
		}
		var part, wish models.Wish
		record := tx.
			Where("wishes.id = ? AND wishes.received_from_id = ?", partID, wishID).
			Where(receivedCondition, false).
			Limit(1).
			Find(&part)
		if record.Error != nil {
			return record.Error
		} else if record.RowsAffected == 0 {
			return ErrReceivedWishNotFound
		}
		record = tx.Where("wishes.id = ? AND (wishes.enabled = ? OR wishes.received_at IS NOT NULL)", wishID, true).Limit(1).Find(&wish)
		if record.Error != nil {
			return record.Error
		} else if record.RowsAffected == 0 {
			return ErrWishNotFound
		}

		wishColumns := map[string]interface{}{"quantity": min(wish.Quantity+part.Quantity, maxQuantity)}
		partColumns := map[string]interface{}{"received_at": nil}
		if !wish.Enabled {
			if tell, err = reopenClaims(tx, wishID, models.WishClaimWishReceivedInPart); err != nil {
				return err
			}
			wishColumns = map[string]interface{}{"quantity": part.Quantity, "enabled": true, "received_at": nil}
			partColumns = map[string]interface{}{"quantity": wish.Quantity, "received_at": wish.ReceivedAt}
		}
		if err := tx.Model(&models.Wish{}).Where("wishes.id = ?", wishID).UpdateColumns(wishColumns).Error; err != nil {
			return err
		}
		return tx.Model(&models.Wish{}).Where("wishes.id = ?", partID).UpdateColumns(partColumns).Error
	})
	if err != nil {
		return nil, err
	}
	return tell, nil
}

// archiveClaims archives the live claims of a wish for reason, except that
// those in onOccasion were received on their occasion. It returns who was on
// the others and hadn't said they gave the gift.
// Call it inside a transaction that holds lockWishClaims.
func archiveClaims(tx *gorm.DB, wishID uuid.UUID, reason string, onOccasion []uuid.UUID, now time.Time) ([]uuid.UUID, error) {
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

	if len(onOccasion) > 0 {
		if err := tx.Model(&models.WishClaim{}).
			Where("wish_claims.wish_id = ? AND wish_claims.state = ? AND wish_claims.id IN ?", wishID, models.WishClaimActive, onOccasion).
			Updates(archivedColumns(wish, models.WishClaimWishReceived, now)).Error; err != nil {
			return nil, err
		}
	}

	var people []uuid.UUID
	if err := tx.Model(&models.WishClaimParticipant{}).
		Joins("JOIN wish_claims ON wish_claims.id = wish_claim_participants.claim_id AND wish_claims.deleted_at IS NULL").
		Joins("JOIN users ON users.id = wish_claim_participants.user_id AND users.enabled = ?", true).
		Where("wish_claims.wish_id = ? AND wish_claims.state = ? AND wish_claims.progress <> ?", wishID, models.WishClaimActive, models.WishClaimGiven).
		Order("wish_claim_participants.created_at, wish_claim_participants.id").
		Pluck("wish_claim_participants.user_id", &people).Error; err != nil {
		return nil, err
	}
	return people, tx.Model(&models.WishClaim{}).
		Where("wish_claims.wish_id = ? AND wish_claims.state = ?", wishID, models.WishClaimActive).
		Updates(archivedColumns(wish, reason, now)).Error
}

// claimsOfLastReceipt returns the claims that marking a received wish as
// received archived. It can have been received before, so they are told by the
// moment it last was. Call it before received_at changes.
func claimsOfLastReceipt(tx *gorm.DB, wishID uuid.UUID) ([]models.WishClaim, error) {
	var claims []models.WishClaim
	err := tx.
		Where("wish_claims.wish_id = ? AND wish_claims.state = ? AND wish_claims.archive_reason IN ?", wishID, models.WishClaimArchived,
			[]string{models.WishClaimWishReceived, models.WishClaimWishReceivedEarly}).
		Where("wish_claims.archived_at = (SELECT wishes.received_at FROM wishes WHERE wishes.id = ?)", wishID).
		Find(&claims).Error
	return claims, err
}

// reopenClaims gives the people whose claims ended when a wish was received
// the answers of a wish still wanted, for reason, as it is about to be back on
// its lists. A gift they had bought and given on its occasion stays given. It
// returns who has something to answer. Call it before received_at changes.
func reopenClaims(tx *gorm.DB, wishID uuid.UUID, reason string) (tell []uuid.UUID, err error) {
	claims, err := claimsOfLastReceipt(tx, wishID)
	if err != nil {
		return nil, err
	}
	for _, claim := range claims {
		// One they've answered they gave is reopened too, in case they take
		// the answer back.
		if claim.ArchiveReason == models.WishClaimWishReceived && claim.Progress != models.WishClaimPlanned && claim.ProgressBefore != models.WishClaimPlanned {
			continue
		}
		if err := tx.Model(&models.WishClaim{}).Where("wish_claims.id = ?", claim.ID).Update("archive_reason", reason).Error; err != nil {
			return nil, err
		}
		if claim.Progress == models.WishClaimGiven {
			continue
		}
		var people []uuid.UUID
		if err := tx.Model(&models.WishClaimParticipant{}).
			Where("wish_claim_participants.claim_id = ? AND wish_claim_participants.dismissed_at IS NULL", claim.ID).
			Pluck("wish_claim_participants.user_id", &people).Error; err != nil {
			return nil, err
		}
		tell = append(tell, people...)
	}
	return tell, nil
}

// settleOldClaims takes the archived claims of a wish that still ask a user
// something off their page, now that they are on a live claim of it: whatever
// they meant to give, this is it. Call it inside a transaction that holds
// lockWishClaims.
func settleOldClaims(tx *gorm.DB, wishID uuid.UUID, userID uuid.UUID) error {
	var claims []models.WishClaim
	if err := tx.
		Joins("JOIN wish_claim_participants ON wish_claim_participants.claim_id = wish_claims.id AND wish_claim_participants.deleted_at IS NULL AND wish_claim_participants.dismissed_at IS NULL").
		Where("wish_claims.wish_id = ? AND wish_claims.state = ? AND wish_claim_participants.user_id = ?", wishID, models.WishClaimArchived, userID).
		Find(&claims).Error; err != nil {
		return err
	}
	settled := []uuid.UUID{}
	for _, claim := range claims {
		if claim.EndsWithNewClaim() {
			settled = append(settled, claim.ID)
		}
	}
	if len(settled) == 0 {
		return nil
	}
	return tx.Model(&models.WishClaimParticipant{}).
		Where("wish_claim_participants.claim_id IN ? AND wish_claim_participants.user_id = ?", settled, userID).
		Update("dismissed_at", time.Now()).Error
}

// archivedColumns are what archiving a claim of wish sets on it.
func archivedColumns(wish models.Wish, reason string, now time.Time) map[string]interface{} {
	return map[string]interface{}{
		"state":          models.WishClaimArchived,
		"enabled":        false,
		"archived_at":    now,
		"archive_reason": reason,
		"wish_name":      wish.Name,
		"wish_price":     wish.Price,
		// An answer from when the claim was last archived can't be undone now.
		"progress_before": "",
	}
}

// restoredColumns undo archivedColumns.
func restoredColumns() map[string]interface{} {
	return map[string]interface{}{
		"state":          models.WishClaimActive,
		"enabled":        true,
		"archived_at":    nil,
		"archive_reason": "",
		"wish_name":      "",
		"wish_price":     nil,

		"progress_before": "",
	}
}

// ArchiveClaimOfRemovedWish archives a live claim whose people, userIDs, can
// no longer see the wish, so that a gift they gave stays in their history and
// they can say whether they gave one they had bought. It does nothing and
// returns false for a claim that got no further than planning, or that
// someone else is on too.
func ArchiveClaimOfRemovedWish(wishID uuid.UUID, claimID uuid.UUID, userIDs []uuid.UUID) (archived bool, err error) {
	err = Instance.Transaction(func(tx *gorm.DB) error {
		if err := lockWishClaims(tx, wishID); err != nil {
			return err
		}
		var others int64
		if err := tx.Model(&models.WishClaimParticipant{}).
			Joins("JOIN users ON users.id = wish_claim_participants.user_id AND users.enabled = ?", true).
			Where("wish_claim_participants.claim_id = ? AND wish_claim_participants.user_id NOT IN ?", claimID, userIDs).
			Count(&others).Error; err != nil {
			return err
		} else if others > 0 {
			return nil
		}
		var wish models.Wish
		if err := tx.Select("wishes.id", "wishes.name", "wishes.price").Where("wishes.id = ?", wishID).Take(&wish).Error; err != nil {
			return err
		}
		record := tx.Model(&models.WishClaim{}).
			Where("wish_claims.id = ? AND wish_claims.wish_id = ? AND wish_claims.state = ? AND wish_claims.progress IN ?",
				claimID, wishID, models.WishClaimActive, []string{models.WishClaimBought, models.WishClaimGiven}).
			Updates(archivedColumns(wish, models.WishClaimWishRemoved, time.Now()))
		archived = record.RowsAffected == 1
		return record.Error
	})
	return archived && err == nil, err
}

// RestoreWishClaim makes a claim of a wish still wanted (see
// models.WishClaim.CanResume) live again, with its plan as it was, for someone
// on it who goes on giving the gift. others are the rest of the people back on
// it, who may not know. It covers as many units as before, or as many as are left. Those
// who have dismissed it, or claimed the wish anew, are taken off it.
//
// It returns ErrArchivedClaimNotFound when the user is on no such claim,
// ErrAlreadyOnWishClaim when they are on a live one, ErrWishAlreadyClaimed
// when no units are left, and ErrClaimedWishNotFound when the wish is on no
// list any more.
func RestoreWishClaim(wishID uuid.UUID, claimID uuid.UUID, userID uuid.UUID) (others []uuid.UUID, err error) {
	err = Instance.Transaction(func(tx *gorm.DB) error {
		if err := lockWishClaims(tx, wishID); err != nil {
			return err
		}
		var live int64
		if err := tx.Model(&models.Wish{}).
			Where("wishes.id = ? AND wishes.enabled = ?", wishID, true).
			Count(&live).Error; err != nil {
			return err
		} else if live == 0 {
			return ErrClaimedWishNotFound
		}

		// Checked first, as claiming the wish anew took this claim off their
		// page.
		if existing, err := claimOfUser(tx, wishID, userID); err != nil {
			return err
		} else if existing != nil && existing.ID != claimID {
			return ErrAlreadyOnWishClaim
		}
		claim, err := archivedClaimOfUser(tx, claimID, userID)
		if err != nil {
			return err
		} else if claim.WishID != wishID || !claim.CanResume() {
			return ErrArchivedClaimNotFound
		}
		left, err := unclaimedUnits(tx, wishID)
		if err != nil {
			return err
		} else if left < 1 {
			return &UnitsUnavailableError{}
		}

		var participants []models.WishClaimParticipant
		if err := tx.Where("wish_claim_participants.claim_id = ?", claimID).Find(&participants).Error; err != nil {
			return err
		}
		for _, participant := range participants {
			leaves := participant.DismissedAt != nil
			if !leaves {
				existing, err := claimOfUser(tx, wishID, participant.UserID)
				if err != nil {
					return err
				}
				leaves = existing != nil
			}
			if !leaves {
				if participant.UserID != userID {
					others = append(others, participant.UserID)
				}
			} else {
				if err := takeOffClaim(tx, claim, participant.UserID); err != nil {
					return err
				}
				if participant.UserID == claim.UserID {
					// takeOffClaim passed the claim on.
					if err := tx.Where("wish_claims.id = ?", claimID).Take(&claim).Error; err != nil {
						return err
					}
				}
			}
		}

		columns := restoredColumns()
		columns["quantity"] = min(claim.Quantity, left)
		columns["resumed_at"] = time.Now()
		if err := tx.Model(&models.WishClaim{}).Where("wish_claims.id = ?", claimID).Updates(columns).Error; err != nil {
			return err
		}
		for _, personID := range append([]uuid.UUID{userID}, others...) {
			if err := settleOldClaims(tx, wishID, personID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return others, nil
}

// receivedCondition limits wishes to the received ones. Its argument is
// false.
const receivedCondition = "wishes.enabled = ? AND wishes.received_at IS NOT NULL"

// PutBackWish puts a received wish back on the wishlists it was on, and on
// wishlistID too when that is given. With restoreClaims, the claims that
// marking it as received archived are live again, each with its plan as it
// was, whatever its people have answered since.
//
// Without it, their people get to answer whether they are still giving the
// gift; see reopenClaims.
//
// It returns who to tell. Whose claim is back is told if they haven't given
// the gift, and were told the wish was received or have dismissed the claim;
// without restoreClaims, whoever has something to answer is.
func PutBackWish(wishID uuid.UUID, restoreClaims bool, wishlistID *uuid.UUID) (tell []uuid.UUID, err error) {
	err = Instance.Transaction(func(tx *gorm.DB) error {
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

		// Nobody could claim the wish since it was received, so the units of
		// the claims that ended then are still free.
		if !restoreClaims {
			if tell, err = reopenClaims(tx, wishID, models.WishClaimWishWantedAgain); err != nil {
				return err
			}
		} else {
			claims, err := claimsOfLastReceipt(tx, wishID)
			if err != nil {
				return err
			}
			for _, claim := range claims {
				var participants []models.WishClaimParticipant
				if err := tx.Where("wish_claim_participants.claim_id = ?", claim.ID).Find(&participants).Error; err != nil {
					return err
				}
				for _, participant := range participants {
					if claim.Progress != models.WishClaimGiven && (participant.DismissedAt != nil || claim.ArchiveReason == models.WishClaimWishReceivedEarly) {
						tell = append(tell, participant.UserID)
					}
				}
				if err := tx.Model(&models.WishClaimParticipant{}).
					Where("wish_claim_participants.claim_id = ?", claim.ID).
					Update("dismissed_at", nil).Error; err != nil {
					return err
				}
				if err := tx.Model(&models.WishClaim{}).Where("wish_claims.id = ?", claim.ID).Updates(restoredColumns()).Error; err != nil {
					return err
				}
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
			UpdateColumns(map[string]interface{}{"enabled": true, "received_at": nil, "received_from_id": nil}).Error
	})
	if err != nil {
		return nil, err
	}
	return tell, nil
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
// first, without those they have dismissed.
func GetArchivedClaimsOfUser(userID uuid.UUID) ([]models.WishClaim, error) {
	claims := []models.WishClaim{}
	err := Instance.
		Joins("JOIN wish_claim_participants ON wish_claim_participants.claim_id = wish_claims.id AND wish_claim_participants.deleted_at IS NULL AND wish_claim_participants.dismissed_at IS NULL").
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
		if claim.Progress == models.WishClaimGiven {
			return nil
		}
		return tx.Model(&models.WishClaim{}).
			Where("wish_claims.id = ?", claim.ID).
			Updates(map[string]interface{}{"progress": models.WishClaimGiven, "progress_before": claim.Progress}).Error
	})
}

// UndoArchivedClaimAnswer takes back what a user last did to an archived
// claim: DismissArchivedClaim, or else ConfirmClaimGiven. It returns
// ErrArchivedClaimNotFound when there is nothing to take back, and
// ErrAlreadyOnWishClaim when they have claimed the wish again, which settled
// the question.
func UndoArchivedClaimAnswer(claimID uuid.UUID, userID uuid.UUID) error {
	var participant models.WishClaimParticipant
	record := Instance.
		Where("wish_claim_participants.claim_id = ? AND wish_claim_participants.user_id = ?", claimID, userID).
		Limit(1).
		Find(&participant)
	if record.Error != nil {
		return record.Error
	} else if record.RowsAffected == 0 {
		return ErrArchivedClaimNotFound
	}
	var claim models.WishClaim
	if err := Instance.Where("wish_claims.id = ?", claimID).Limit(1).Find(&claim).Error; err != nil {
		return err
	}
	wishID := claim.WishID
	return Instance.Transaction(func(tx *gorm.DB) error {
		claim, participant = models.WishClaim{}, models.WishClaimParticipant{}
		if err := lockWishClaims(tx, wishID); errors.Is(err, ErrClaimedWishNotFound) {
			return ErrArchivedClaimNotFound
		} else if err != nil {
			return err
		}
		record := tx.
			Where("wish_claims.id = ? AND wish_claims.state = ?", claimID, models.WishClaimArchived).
			Limit(1).
			Find(&claim)
		if record.Error != nil {
			return record.Error
		} else if record.RowsAffected == 0 {
			return ErrArchivedClaimNotFound
		}
		record = tx.
			Where("wish_claim_participants.claim_id = ? AND wish_claim_participants.user_id = ?", claimID, userID).
			Limit(1).
			Find(&participant)
		if record.Error != nil {
			return record.Error
		} else if record.RowsAffected == 0 || participant.DismissedAt == nil && claim.ProgressBefore == "" {
			return ErrArchivedClaimNotFound
		}

		dismissed := participant.DismissedAt != nil
		if !dismissed {
			claim.Progress = claim.ProgressBefore
		}
		if claim.EndsWithNewClaim() {
			if live, err := claimOfUser(tx, claim.WishID, userID); err != nil {
				return err
			} else if live != nil {
				return ErrAlreadyOnWishClaim
			}
		}
		if dismissed {
			return tx.Model(&models.WishClaimParticipant{}).
				Where("wish_claim_participants.id = ?", participant.ID).
				Update("dismissed_at", nil).Error
		}
		return tx.Model(&models.WishClaim{}).
			Where("wish_claims.id = ?", claimID).
			Updates(map[string]interface{}{"progress": claim.Progress, "progress_before": ""}).Error
	})
}

// DismissArchivedClaim takes an archived claim off the user's "My claims"
// page. Anyone else on it keeps it, without the user.
func DismissArchivedClaim(claimID uuid.UUID, userID uuid.UUID) error {
	return changeArchivedClaim(claimID, userID, func(tx *gorm.DB, claim models.WishClaim) error {
		return tx.Model(&models.WishClaimParticipant{}).
			Where("wish_claim_participants.claim_id = ? AND wish_claim_participants.user_id = ?", claim.ID, userID).
			Update("dismissed_at", time.Now()).Error
	})
}

// archivedClaimOfUser returns an archived claim the user is on and hasn't
// dismissed, or ErrArchivedClaimNotFound.
func archivedClaimOfUser(tx *gorm.DB, claimID uuid.UUID, userID uuid.UUID) (models.WishClaim, error) {
	var claim models.WishClaim
	record := tx.
		Joins("JOIN wish_claim_participants ON wish_claim_participants.claim_id = wish_claims.id AND wish_claim_participants.deleted_at IS NULL AND wish_claim_participants.dismissed_at IS NULL").
		Where("wish_claims.id = ? AND wish_claims.state = ? AND wish_claim_participants.user_id = ?", claimID, models.WishClaimArchived, userID).
		Limit(1).
		Find(&claim)
	if record.Error == nil && record.RowsAffected == 0 {
		return claim, ErrArchivedClaimNotFound
	}
	return claim, record.Error
}

// changeArchivedClaim runs change on an archived claim the user is on, under
// its wish's claim lock, so the wish isn't put back halfway through. It
// returns ErrArchivedClaimNotFound when they are on no such claim.
func changeArchivedClaim(claimID uuid.UUID, userID uuid.UUID, change func(tx *gorm.DB, claim models.WishClaim) error) error {
	// Read first, as the lock is on the wish and has to be the transaction's
	// first statement.
	claim, err := archivedClaimOfUser(Instance, claimID, userID)
	if err != nil {
		return err
	}
	return Instance.Transaction(func(tx *gorm.DB) error {
		if err := lockWishClaims(tx, claim.WishID); err != nil {
			return err
		}
		claim, err := archivedClaimOfUser(tx, claimID, userID)
		if err != nil {
			return err
		}
		return change(tx, claim)
	})
}

// leaveArchivedClaims takes a user whose account is deleted off their
// archived claims for good, dismissed ones included.
func leaveArchivedClaims(userID uuid.UUID) error {
	var claims []models.WishClaim
	if err := Instance.
		Joins("JOIN wish_claim_participants ON wish_claim_participants.claim_id = wish_claims.id AND wish_claim_participants.deleted_at IS NULL").
		Where("wish_claims.state = ? AND wish_claim_participants.user_id = ?", models.WishClaimArchived, userID).
		Find(&claims).Error; err != nil {
		return err
	}
	for _, claim := range claims {
		if err := Instance.Transaction(func(tx *gorm.DB) error {
			if err := lockWishClaims(tx, claim.WishID); err != nil {
				return err
			}
			return takeOffClaim(tx, claim, userID)
		}); err != nil {
			return err
		}
	}
	return nil
}
