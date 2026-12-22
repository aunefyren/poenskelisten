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

// WishClaimPlan is a claim's plan as stored: its progress, its note, its own
// price (nil when it goes by the wish's), and what each person on it pays,
// by user ID. A person who hasn't said what they pay is in Contributions
// with nil.
type WishClaimPlan struct {
	Progress      string
	Note          string
	Price         *float64
	Contributions map[uuid.UUID]*float64
}

// GetWishClaimPlan returns the plan of a claim. It returns
// ErrJoinedClaimNotFound when there is no such claim.
func GetWishClaimPlan(claimID uuid.UUID) (WishClaimPlan, error) {
	var claim models.WishClaim
	record := Instance.
		Select("wish_claims.id", "wish_claims.progress", "wish_claims.note", "wish_claims.price").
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
		Price:         claim.Price,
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

// ErrNotOnWishClaim means a change to a claim names someone who isn't on it:
// an amount for them, or taking them off it.
var ErrNotOnWishClaim = errors.New("That person isn't on this claim.")

// ErrRemovingWishClaimOrganizer means the organizer of a claim tried to take
// themselves off it as they would a co-buyer; they unclaim instead.
var ErrRemovingWishClaimOrganizer = errors.New("The organizer can't be taken off their own claim.")

// ErrWishClaimAddingClosed means the organizer of a claim tried to put
// someone on it while the wish has another claim they can't see the people
// on: a refusal would tell them who is buying it.
var ErrWishClaimAddingClosed = errors.New("Nobody can be added to this claim while someone else is buying the wish.")

// WishHasOtherLiveClaims reports whether a wish has a live claim besides the
// one with claimID.
func WishHasOtherLiveClaims(wishID uuid.UUID, claimID uuid.UUID) (bool, error) {
	return hasOtherLiveClaims(Instance, wishID, claimID)
}

func hasOtherLiveClaims(tx *gorm.DB, wishID uuid.UUID, claimID uuid.UUID) (bool, error) {
	var count int64
	err := tx.Model(&models.WishClaim{}).
		Where("wish_claims.wish_id = ? AND wish_claims.id <> ?", wishID, claimID).
		Where(liveClaimCondition, models.WishClaimActive, true).
		Count(&count).Error
	return count > 0, err
}

// WishClaimPlanChange is a change to a claim and its plan: each field that
// isn't nil is set. Contribution is the changing user's own; with
// ClearContribution it is removed instead. Price is the claim's own price;
// with ClearPrice it goes back to the wish's. Contributions sets what each
// person in it pays, nil clearing it. Quantity, OpenToJoin,
// AddParticipants and RemoveParticipants are the claim's own settings,
// which only its organizer may change, as only they may set what others pay.
// With RefuseIfOtherClaims, nobody is added while the wish has another live
// claim: for an organizer who can't see who is on the others.
type WishClaimPlanChange struct {
	Progress            *string
	Note                *string
	Contribution        *float64
	ClearContribution   bool
	Price               *float64
	ClearPrice          bool
	Contributions       map[uuid.UUID]*float64
	Quantity            *int
	OpenToJoin          *bool
	AddParticipants     []uuid.UUID
	RemoveParticipants  []uuid.UUID
	RefuseIfOtherClaims bool
}

// organizerOnly reports whether change needs the claim's organizer: it
// changes the claim's settings or people, or what someone but userID pays.
func (change WishClaimPlanChange) organizerOnly(userID uuid.UUID) bool {
	if change.Quantity != nil || change.OpenToJoin != nil || len(change.AddParticipants) > 0 || len(change.RemoveParticipants) > 0 {
		return true
	}
	for personID := range change.Contributions {
		if personID != userID {
			return true
		}
	}
	return false
}

// UpdateWishClaimPlan changes the plan of the user's live claim of a wish.
// Anyone on the claim may change its progress, note and price, since they
// buy it together, and what they pay themselves; only the organizer may
// change how many units it covers, whether others can chip in, who is on
// it and what the others pay (ErrNotWishClaimOrganizer for anyone else).
// People are taken off before others are added, and amounts set last, so a
// person added can be given an amount at once. Everything is saved or
// nothing is. It returns ErrWishClaimNotFound when the user is on no live
// claim of the wish, an UnitsUnavailableError when the wish hasn't the
// units asked for left, ErrAlreadyOnWishClaim when someone added is on a
// live claim of the wish already, ErrNotOnWishClaim when an amount or a
// removal names someone not on the claim, and ErrRemovingWishClaimOrganizer
// when the organizer is among those taken off, and ErrWishClaimAddingClosed
// when RefuseIfOtherClaims stops anyone being added. Whether those added may
// claim the wish at all is for the caller to check.
func UpdateWishClaimPlan(wishID uuid.UUID, userID uuid.UUID, change WishClaimPlanChange) error {
	contributions := make(map[uuid.UUID]*float64, len(change.Contributions)+1)
	for personID, amount := range change.Contributions {
		contributions[personID] = amount
	}
	if change.ClearContribution {
		contributions[userID] = nil
	} else if change.Contribution != nil {
		contributions[userID] = change.Contribution
	}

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
		} else if change.organizerOnly(userID) && claim.UserID != userID {
			return ErrNotWishClaimOrganizer
		}
		if change.RefuseIfOtherClaims && len(change.AddParticipants) > 0 {
			if others, err := hasOtherLiveClaims(tx, wishID, claim.ID); err != nil {
				return err
			} else if others {
				return ErrWishClaimAddingClosed
			}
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
		if change.ClearPrice {
			changes["price"] = nil
		} else if change.Price != nil {
			changes["price"] = *change.Price
		}
		if len(changes) > 0 {
			if err := tx.Model(&models.WishClaim{}).
				Where("wish_claims.id = ?", claim.ID).
				Updates(changes).Error; err != nil {
				return err
			}
		}

		if err := changeClaimParticipants(tx, wishID, claim.ID, userID, change.RemoveParticipants, change.AddParticipants); err != nil {
			return err
		}

		if len(contributions) == 0 {
			return nil
		}
		var onClaim []uuid.UUID
		if err := tx.Model(&models.WishClaimParticipant{}).
			Where("wish_claim_participants.claim_id = ?", claim.ID).
			Pluck("wish_claim_participants.user_id", &onClaim).Error; err != nil {
			return err
		}
		on := make(map[uuid.UUID]bool, len(onClaim))
		for _, personID := range onClaim {
			on[personID] = true
		}
		for personID, amount := range contributions {
			if !on[personID] {
				return ErrNotOnWishClaim
			}
			var value interface{}
			if amount != nil {
				value = *amount
			}
			if err := tx.Model(&models.WishClaimParticipant{}).
				Where("wish_claim_participants.claim_id = ? AND wish_claim_participants.user_id = ?", claim.ID, personID).
				Update("contribution", value).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// changeClaimParticipants takes the people in remove off a claim, then puts
// the people in add on it, as UpdateWishClaimPlan describes. organizerID
// can't be taken off. Call it inside a transaction that holds
// lockWishClaims.
func changeClaimParticipants(tx *gorm.DB, wishID uuid.UUID, claimID uuid.UUID, organizerID uuid.UUID, remove []uuid.UUID, add []uuid.UUID) error {
	for _, personID := range remove {
		if personID == organizerID {
			return ErrRemovingWishClaimOrganizer
		}
		record := tx.Unscoped().
			Where("wish_claim_participants.claim_id = ? AND wish_claim_participants.user_id = ?", claimID, personID).
			Delete(&models.WishClaimParticipant{})
		if record.Error != nil {
			return record.Error
		} else if record.RowsAffected == 0 {
			return ErrNotOnWishClaim
		}
	}
	for _, personID := range add {
		if existing, err := claimOfUser(tx, wishID, personID); err != nil {
			return err
		} else if existing != nil {
			return ErrAlreadyOnWishClaim
		}
		participant := models.WishClaimParticipant{ClaimID: claimID, UserID: personID}
		participant.ID = uuid.New()
		if err := tx.Create(&participant).Error; err != nil {
			return err
		}
	}
	return nil
}
