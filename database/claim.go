package database

import (
	"errors"

	"aunefyren/poenskelisten/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// GetLiveClaimWishIDsOfUser returns the wishes the user is on a live claim
// of, each once, oldest claim first.
func GetLiveClaimWishIDsOfUser(userID uuid.UUID) ([]uuid.UUID, error) {
	var claims []models.WishClaim
	if err := Instance.
		Select("wish_claims.id", "wish_claims.wish_id").
		Joins("JOIN wish_claim_participants ON wish_claim_participants.claim_id = wish_claims.id AND wish_claim_participants.deleted_at IS NULL").
		Joins("JOIN wishes ON wishes.id = wish_claims.wish_id AND wishes.deleted_at IS NULL AND wishes.enabled = ?", true).
		Where("wish_claim_participants.user_id = ?", userID).
		Where(liveClaimCondition, models.WishClaimActive, true).
		Order("wish_claims.created_at, wish_claims.id").
		Find(&claims).Error; err != nil {
		return []uuid.UUID{}, err
	}

	seen := map[uuid.UUID]bool{}
	wishIDs := make([]uuid.UUID, 0, len(claims))
	for _, claim := range claims {
		if !seen[claim.WishID] {
			seen[claim.WishID] = true
			wishIDs = append(wishIDs, claim.WishID)
		}
	}
	return wishIDs, nil
}

// claimUnitsChange returns how many units claim may cover once its organizer
// asks for quantity (at least one), or an UnitsUnavailableError naming the
// most it could cover when the wish hasn't that many left. Call it inside a
// transaction that holds lockWishClaims.
func claimUnitsChange(tx *gorm.DB, wishID uuid.UUID, claim models.WishClaim, quantity int) (int, error) {
	units := max(quantity, 1)
	if units > claim.Quantity {
		left, err := unclaimedUnits(tx, wishID)
		if err != nil {
			return 0, err
		} else if units-claim.Quantity > left {
			return 0, &UnitsUnavailableError{Available: claim.Quantity + max(left, 0)}
		}
	}
	return units, nil
}

// GetLiveClaimOfUser returns the live claim of a wish the user is on, or nil
// when they are on none.
func GetLiveClaimOfUser(wishID uuid.UUID, userID uuid.UUID) (*models.WishClaim, error) {
	return claimOfUser(Instance, wishID, userID)
}

// WishClaimPlan is a claim's plan as stored: its progress, its note, and
// what each person on it pays, by user ID. A person who hasn't said what they
// pay is in Contributions with nil.
type WishClaimPlan struct {
	Progress      string
	Note          string
	Contributions map[uuid.UUID]*float64
}

// GetWishClaimPlan returns the plan of a claim. It returns
// ErrJoinedClaimNotFound when there is no such claim.
func GetWishClaimPlan(claimID uuid.UUID) (WishClaimPlan, error) {
	var claim models.WishClaim
	record := Instance.
		Select("wish_claims.id", "wish_claims.progress", "wish_claims.note").
		Where("wish_claims.id = ?", claimID).
		Limit(1).
		Find(&claim)
	if record.Error != nil {
		return WishClaimPlan{}, record.Error
	} else if record.RowsAffected == 0 {
		return WishClaimPlan{}, ErrJoinedClaimNotFound
	}

	var participants []models.WishClaimParticipant
	if err := Instance.
		Where("wish_claim_participants.claim_id = ?", claimID).
		Find(&participants).Error; err != nil {
		return WishClaimPlan{}, err
	}

	plan := WishClaimPlan{
		Progress:      claim.Progress,
		Note:          claim.Note,
		Contributions: make(map[uuid.UUID]*float64, len(participants)),
	}
	// A claim from before progress existed may read back empty on a database
	// that didn't fill in the column's default.
	if plan.Progress == "" {
		plan.Progress = models.WishClaimPlanned
	}
	for _, participant := range participants {
		plan.Contributions[participant.UserID] = participant.Contribution
	}
	return plan, nil
}

// WishClaimPlanChange is a change to a claim and its plan: each field that
// isn't nil is set. Contribution is the changing user's own; with
// ClearContribution it is removed instead. Quantity and OpenToJoin are the
// claim's own settings, which only its organizer may change.
type WishClaimPlanChange struct {
	Progress          *string
	Note              *string
	Contribution      *float64
	ClearContribution bool
	Quantity          *int
	OpenToJoin        *bool
}

// UpdateWishClaimPlan changes the plan of the user's live claim of a wish.
// Anyone on the claim may change its progress and note, since they buy it
// together, but each person sets only what they pay themselves, and only the
// organizer may change how many units it covers or whether others can chip
// in (ErrNotWishClaimOrganizer for anyone else). Everything is saved or
// nothing is. It returns ErrWishClaimNotFound when the user is on no live
// claim of the wish, and an UnitsUnavailableError when the wish hasn't the
// units asked for left.
func UpdateWishClaimPlan(wishID uuid.UUID, userID uuid.UUID, change WishClaimPlanChange) error {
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
		} else if (change.Quantity != nil || change.OpenToJoin != nil) && claim.UserID != userID {
			return ErrNotWishClaimOrganizer
		}

		changes := map[string]interface{}{}
		if change.Quantity != nil {
			units, err := claimUnitsChange(tx, wishID, *claim, *change.Quantity)
			if err != nil {
				return err
			}
			changes["quantity"] = units
		}
		if change.OpenToJoin != nil {
			changes["open_to_join"] = *change.OpenToJoin
		}
		if change.Progress != nil {
			changes["progress"] = *change.Progress
		}
		if change.Note != nil {
			changes["note"] = *change.Note
		}
		if len(changes) > 0 {
			if err := tx.Model(&models.WishClaim{}).
				Where("wish_claims.id = ?", claim.ID).
				Updates(changes).Error; err != nil {
				return err
			}
		}

		if change.Contribution != nil || change.ClearContribution {
			var amount interface{}
			if !change.ClearContribution {
				amount = *change.Contribution
			}
			if err := tx.Model(&models.WishClaimParticipant{}).
				Where("wish_claim_participants.claim_id = ? AND wish_claim_participants.user_id = ?", claim.ID, userID).
				Update("contribution", amount).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
