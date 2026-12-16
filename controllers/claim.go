package controllers

import (
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/middlewares"
	"aunefyren/poenskelisten/models"
	"aunefyren/poenskelisten/utilities"
	"errors"
	"math"
	"net/http"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// maxClaimNoteLength caps the note people on a claim share, in characters.
const maxClaimNoteLength = 1000

// maxClaimContribution caps what one person may say they pay toward a claim,
// so a typo can't turn into a number the page can't show.
const maxClaimContribution = 1e9

// claimHasParticipant reports whether a user is on a claim. Called before the
// claim's people are masked, so every ID is still there.
func claimHasParticipant(claim models.WishClaimObject, userID uuid.UUID) bool {
	for _, participant := range claim.Participants {
		if participant.ID == userID {
			return true
		}
	}
	return claim.User.ID == userID
}

// maskedClaimPlan reads a claim's plan and lists what each person on it pays
// in the claim's order, each person masked by mask, the same function the
// claim's participants are masked by.
func maskedClaimPlan(claim models.WishClaimObject, mask func(models.UserMinimal) (models.UserMinimal, error)) (models.WishClaimPlan, error) {
	stored, err := database.GetWishClaimPlan(claim.ID)
	if err != nil {
		return models.WishClaimPlan{}, err
	}
	plan := models.WishClaimPlan{
		Progress:      stored.Progress,
		Note:          stored.Note,
		Contributions: make([]models.WishClaimContributionObject, 0, len(claim.Participants)),
	}
	for _, participant := range claim.Participants {
		masked, err := mask(participant)
		if err != nil {
			return models.WishClaimPlan{}, err
		}
		plan.Contributions = append(plan.Contributions, models.WishClaimContributionObject{
			User:   masked,
			Amount: stored.Contributions[participant.ID],
		})
	}
	return plan, nil
}

// claimOverviewForWish returns the user's claim of a wish as the "My claims"
// page lists it, or nil when there is none to list: the user is on no live
// claim of it, can't see any of its lists, or has come to manage one, which
// hides its claims from them. See claimWishlist for the list it is shown
// through.
func claimOverviewForWish(userID uuid.UUID, wishID uuid.UUID) (*models.ClaimOverviewObject, error) {
	wishlist, err := claimWishlist(userID, wishID)
	if err != nil || wishlist == nil {
		return nil, err
	}

	wish, err := database.GetWishOnWishlist(wishID, wishlist.ID)
	if err != nil || wish == nil {
		return nil, err
	}
	wishObject, err := convertWishToWishObject(*wish, &userID, true)
	if err != nil {
		return nil, err
	}

	// Only the user's own claim has a plan, so a wish without one has no
	// claim of theirs the user may see.
	for _, claim := range wishObject.WishClaim {
		if claim.Plan == nil {
			continue
		}
		overview := models.ClaimOverviewObject{
			Wish: wishObject,
			Wishlist: models.ClaimWishlistObject{
				ID:      wishlist.ID,
				Name:    wishlist.Name,
				Date:    wishlist.Date,
				Expires: wishlist.Expires == nil || *wishlist.Expires,
			},
		}
		return &overview, nil
	}
	return nil, nil
}

// claimWishlist returns the wishlist the "My claims" page lists the user's
// claim of a wish under: the list the claim was made through, the occasion
// its buyers had in mind, while the wish is still on it and the user can see
// it. Someone who joined through another list, or any claim from before the
// list was kept, gets the first of the wish's claimable lists the user can
// see, or else the first they can see at all. It returns nil when the user is
// on no live claim of the wish or can see none of its lists.
func claimWishlist(userID uuid.UUID, wishID uuid.UUID) (*models.Wishlist, error) {
	claim, err := database.GetLiveClaimOfUser(wishID, userID)
	if err != nil || claim == nil {
		return nil, err
	}
	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		return nil, err
	}

	if claim.WishlistID != nil {
		if wishlist, found := findWishlist(wishlists, *claim.WishlistID); found {
			canView, err := userCanViewWishlist(userID, wishlist.ID)
			if err != nil {
				return nil, err
			} else if canView {
				return &wishlist, nil
			}
		}
	}

	wishlist, err := firstWishlistUserCanView(userID, wishlists, true)
	if err != nil || wishlist != nil {
		return wishlist, err
	}
	return firstWishlistUserCanView(userID, wishlists, false)
}

// sharesWishlist reports whether two users can both see one of wishlists.
func sharesWishlist(userID uuid.UUID, otherID uuid.UUID, wishlists []models.Wishlist) (bool, error) {
	for _, wishlist := range wishlists {
		canView, err := userCanViewWishlist(userID, wishlist.ID)
		if err != nil {
			return false, err
		} else if !canView {
			continue
		}
		otherCanView, err := userCanViewWishlist(otherID, wishlist.ID)
		if err != nil {
			return false, err
		} else if otherCanView {
			return true, nil
		}
	}
	return false, nil
}

// validClaimPlan reports whether a claim's note and the caller's share, as a
// request sets them (nil when it leaves one out), are ones a plan can hold.
// When not, it has answered with a 400 naming the field.
func validClaimPlan(context *gin.Context, note *string, contribution *float64) bool {
	if note != nil && utf8.RuneCountInString(*note) > maxClaimNoteLength {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The note can be at most 1000 characters long.", "field": "note"})
		context.Abort()
		return false
	} else if contribution != nil && (math.IsNaN(*contribution) || *contribution < 0 || *contribution > maxClaimContribution) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Your share must be zero or more.", "field": "contribution"})
		context.Abort()
		return false
	}
	return true
}

// GetMyClaim returns the caller's claim of a wish with its plan, as the "My
// claims" page lists it (GET /wishes/:wish_id/claim), for the dialog that
// shows and changes it from any page.
func GetMyClaim(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	wishID, err := utilities.ParseID(context.Param("wish_id"))
	if err != nil {
		logger.Log.Error("Failed to parse wish ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wish ID."})
		context.Abort()
		return
	}

	overview, err := claimOverviewForWish(userID, wishID)
	if err != nil {
		logger.Log.Error("Failed to get the claim of wish '" + wishID.String() + "'. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get your claim."})
		context.Abort()
		return
	} else if overview == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You haven't claimed this wish."})
		context.Abort()
		return
	}
	context.JSON(http.StatusOK, gin.H{"message": "Claim retrieved.", "claim": overview})
}

// claimOccasionPassed reports whether a claim's wishlist is past its date,
// so the "My claims" page lists it after the coming ones.
func claimOccasionPassed(wishlist models.ClaimWishlistObject, now time.Time) bool {
	return wishlist.Expires && wishlist.Date != nil && wishlist.Date.Before(now)
}

// sortClaimOverviews orders claims for the "My claims" page: coming
// occasions first, soonest first, then lists that don't expire, then the
// ones that have passed, most recent first. Claims on one list stay together
// in the order they were made.
func sortClaimOverviews(claims []models.ClaimOverviewObject, now time.Time) {
	rank := func(wishlist models.ClaimWishlistObject) int {
		switch {
		case claimOccasionPassed(wishlist, now):
			return 2
		case !wishlist.Expires || wishlist.Date == nil:
			return 1
		}
		return 0
	}
	sort.SliceStable(claims, func(i, j int) bool {
		a, b := claims[i].Wishlist, claims[j].Wishlist
		if rank(a) != rank(b) {
			return rank(a) < rank(b)
		}
		if a.Date != nil && b.Date != nil && !a.Date.Equal(*b.Date) {
			if rank(a) == 2 {
				return a.Date.After(*b.Date)
			}
			return a.Date.Before(*b.Date)
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID.String() < b.ID.String()
	})
}

// GetMyClaims lists the caller's live claims (GET /claims), each with its
// wish as the caller sees it and the plan they share with whoever else is on
// it.
func GetMyClaims(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	wishIDs, err := database.GetLiveClaimWishIDsOfUser(userID)
	if err != nil {
		logger.Log.Error("Failed to get the claims of the user. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get your claims."})
		context.Abort()
		return
	}

	claims := make([]models.ClaimOverviewObject, 0, len(wishIDs))
	for _, wishID := range wishIDs {
		overview, err := claimOverviewForWish(userID, wishID)
		if err != nil {
			logger.Log.Error("Failed to get the claim of wish '" + wishID.String() + "'. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get your claims."})
			context.Abort()
			return
		} else if overview != nil {
			claims = append(claims, *overview)
		}
	}
	sortClaimOverviews(claims, time.Now())

	context.JSON(http.StatusOK, gin.H{"message": "Claims retrieved.", "claims": claims})
}

// UpdateWishClaimPlan changes the plan of the caller's claim of a wish
// (PATCH /wishes/:id/claim/plan): its progress and note, which everyone on
// the claim shares, and what the caller pays. The caller must be able to see
// the claim on the "My claims" page; anyone else gets the same answer as
// someone on no claim of the wish.
func UpdateWishClaimPlan(context *gin.Context) {
	var request models.WishClaimPlanRequest
	if !bindJSON(context, &request) {
		return
	}

	if request.Progress == nil && request.Note == nil && request.Contribution == nil && !request.ClearContribution && request.Quantity == nil && request.OpenToJoin == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Nothing to change on the plan."})
		context.Abort()
		return
	} else if request.Progress != nil && !models.ValidWishClaimProgress(*request.Progress) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The progress must be planned, bought or given.", "field": "progress"})
		context.Abort()
		return
	} else if request.Contribution != nil && request.ClearContribution {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Either set or clear your share, not both.", "field": "contribution"})
		context.Abort()
		return
	} else if request.Quantity != nil && !ValidWishQuantity(*request.Quantity) {
		context.JSON(http.StatusBadRequest, gin.H{"error": wishQuantityError(context), "field": "quantity"})
		context.Abort()
		return
	} else if !validClaimPlan(context, request.Note, request.Contribution) {
		return
	}

	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	wishID, err := utilities.ParseID(context.Param("wish_id"))
	if err != nil {
		logger.Log.Error("Failed to parse wish ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wish ID."})
		context.Abort()
		return
	}

	// Checked before the change, so someone who can't see their claim any
	// more changes nothing, and learns no more than someone on no claim.
	overview, err := claimOverviewForWish(userID, wishID)
	if err != nil {
		logger.Log.Error("Failed to get the claim of wish '" + wishID.String() + "'. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update the plan."})
		context.Abort()
		return
	} else if overview == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You haven't claimed this wish."})
		context.Abort()
		return
	}

	err = database.UpdateWishClaimPlan(wishID, userID, database.WishClaimPlanChange{
		Progress:          request.Progress,
		Note:              request.Note,
		Contribution:      request.Contribution,
		ClearContribution: request.ClearContribution,
		Quantity:          request.Quantity,
		OpenToJoin:        request.OpenToJoin,
	})
	if errors.Is(err, database.ErrWishClaimNotFound) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You haven't claimed this wish."})
		context.Abort()
		return
	} else if errors.Is(err, database.ErrNotWishClaimOrganizer) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Only the person who organizes this claim can change it."})
		context.Abort()
		return
	} else if errors.Is(err, database.ErrWishAlreadyClaimed) {
		context.JSON(http.StatusBadRequest, gin.H{"error": unitsUnavailableMessage(context, err), "field": "quantity"})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to update the plan of a claim. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update the plan."})
		context.Abort()
		return
	}

	overview, err = claimOverviewForWish(userID, wishID)
	if err != nil {
		logger.Log.Error("Failed to get the claim of wish '" + wishID.String() + "'. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the updated plan."})
		context.Abort()
		return
	} else if overview == nil {
		// Everyone left the claim, or the caller lost sight of it, just now.
		context.JSON(http.StatusBadRequest, gin.H{"error": "You haven't claimed this wish."})
		context.Abort()
		return
	}
	context.JSON(http.StatusOK, gin.H{"message": "Plan saved.", "claim": overview})
}
