package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/i18n"
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/middlewares"
	"aunefyren/poenskelisten/models"
	"aunefyren/poenskelisten/utilities"
	"errors"
	"math"
	"net/http"
	"sort"
	"strings"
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
		Price:         stored.Price,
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

// validClaimAmount reports whether amount is one a person may pay toward a
// claim.
func validClaimAmount(amount float64) bool {
	return !math.IsNaN(amount) && amount >= 0 && amount <= maxClaimContribution
}

// validClaimPlan reports whether a claim's note and the caller's share, as a
// request sets them (nil when it leaves one out), are ones a plan can hold.
// When not, it has answered with a 400 naming the field.
func validClaimPlan(context *gin.Context, note *string, contribution *float64) bool {
	if note != nil && utf8.RuneCountInString(*note) > maxClaimNoteLength {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The note can be at most 1000 characters long.", "field": "note"})
		context.Abort()
		return false
	} else if contribution != nil && !validClaimAmount(*contribution) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Your share must be zero or more.", "field": "contribution"})
		context.Abort()
		return false
	}
	return true
}

// claimPlanRequestError checks the parts of a plan change that
// validClaimPlan doesn't: the claim's price, the amounts it sets for each
// person, and the people it adds and takes off. It returns the answer's
// error and field when the request can't be saved, for the caller userID;
// an empty error when it can.
func claimPlanRequestError(request models.WishClaimPlanRequest, userID uuid.UUID) (message string, field string) {
	if request.Price != nil && request.ClearPrice {
		return i18n.N("Either set or clear the price, not both."), "price"
	} else if request.Price != nil && (!validClaimAmount(*request.Price) || *request.Price == 0) {
		return i18n.N("The price must be more than zero."), "price"
	}

	listed := map[uuid.UUID]bool{}
	for _, change := range request.Contributions {
		if utilities.HasNilID(change.UserID) {
			return i18n.N("Failed to parse request."), "contributions"
		} else if listed[change.UserID] {
			return i18n.N("Each person can only be given one share."), "contributions"
		} else if change.Amount != nil && !validClaimAmount(*change.Amount) {
			return i18n.N("Each share must be zero or more."), "contributions"
		}
		listed[change.UserID] = true
	}
	if listed[userID] && (request.Contribution != nil || request.ClearContribution) {
		return i18n.N("Either set or clear your share, not both."), "contribution"
	}

	added := map[uuid.UUID]bool{}
	for _, personID := range request.AddParticipants {
		if utilities.HasNilID(personID) || added[personID] {
			return i18n.N("Failed to parse request."), "participants"
		} else if personID == userID {
			return i18n.N("You are on this claim already."), "participants"
		}
		added[personID] = true
	}
	removed := map[uuid.UUID]bool{}
	for _, personID := range request.RemoveParticipants {
		if utilities.HasNilID(personID) || removed[personID] || added[personID] {
			return i18n.N("Failed to parse request."), "participants"
		} else if personID == userID {
			return i18n.N("To leave your own claim, unclaim it."), "participants"
		}
		removed[personID] = true
	}
	return "", ""
}

// claimCoBuyerCandidates returns the people the organizer of a claim of a
// wish may put on it, by name: everyone who could claim the wish themselves
// through one of its claimable lists that the organizer sees too, leaving
// out the organizer and those in onClaim. Someone buying the wish on another
// claim is listed like anyone else, and adding them is refused, which tells
// the organizer they're buying it. That is only safe when the organizer can
// see who is buying it anyway, so when every such list hides its claimers
// and the wish has a claim besides claimID, adding is closed and nobody is
// listed.
func claimCoBuyerCandidates(organizerID uuid.UUID, wishID uuid.UUID, claimID uuid.UUID, onClaim map[uuid.UUID]bool) (claimCandidates, error) {
	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		return claimCandidates{}, err
	}
	owners := map[uuid.UUID]bool{}
	shared := []uuid.UUID{}
	showsClaimers := false
	for _, wishlist := range wishlists {
		owners[wishlist.OwnerID] = true
		if wishlist.Claimable == nil || !*wishlist.Claimable {
			continue
		}
		canView, err := userCanViewWishlist(organizerID, wishlist.ID)
		if err != nil {
			return claimCandidates{}, err
		} else if canView {
			shared = append(shared, wishlist.ID)
			showsClaimers = showsClaimers || wishlist.HideClaimers == nil || !*wishlist.HideClaimers
		}
	}
	if !showsClaimers {
		others, err := database.WishHasOtherLiveClaims(wishID, claimID)
		if err != nil {
			return claimCandidates{}, err
		} else if others {
			return claimCandidates{Users: []models.UserMinimal{}, ClaimersHidden: true, Closed: true}, nil
		}
	}

	memberIDs, err := database.GetMemberIDsOfWishlistGroups(shared)
	if err != nil {
		return claimCandidates{}, err
	}
	candidates := []models.UserMinimal{}
	for _, memberID := range memberIDs {
		if memberID == organizerID || onClaim[memberID] || owners[memberID] {
			continue
		}
		// The rule checkClaimRequest refuses a claim by: whoever helps
		// manage any of the wish's lists never sees its claims.
		manages, err := database.UserManagesAnyWishlistOfWish(memberID, wishID)
		if err != nil {
			return claimCandidates{}, err
		} else if manages {
			continue
		}
		profile, err := database.GetUserProfile(memberID)
		if err != nil {
			return claimCandidates{}, err
		}
		candidates = append(candidates, models.UserMinimal{GormModel: profile.GormModel, FirstName: profile.FirstName, LastName: profile.LastName})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a := strings.ToLower(candidates[i].FirstName + " " + candidates[i].LastName)
		b := strings.ToLower(candidates[j].FirstName + " " + candidates[j].LastName)
		if a != b {
			return a < b
		}
		return candidates[i].ID.String() < candidates[j].ID.String()
	})
	return claimCandidates{Users: candidates, ClaimersHidden: !showsClaimers}, nil
}

// claimCandidates is who the organizer of a claim may put on it. With
// ClaimersHidden, every list they could add someone through hides who claims
// the wish, so nobody may be added while someone else is buying it; Closed
// says that is so now.
type claimCandidates struct {
	Users          []models.UserMinimal
	ClaimersHidden bool
	Closed         bool
}

// organizedClaim returns the caller's live claim of a wish and who is on it,
// by ID, when the caller organizes it. A nil claim means they are on no live
// claim of it; organizes is false when someone else organizes the one they
// are on.
func organizedClaim(userID uuid.UUID, wishID uuid.UUID) (claim *models.WishClaim, onClaim map[uuid.UUID]bool, organizes bool, err error) {
	claim, err = database.GetLiveClaimOfUser(wishID, userID)
	if err != nil || claim == nil {
		return nil, nil, false, err
	} else if claim.UserID != userID {
		return claim, nil, false, nil
	}
	plan, err := database.GetWishClaimPlan(claim.ID)
	if err != nil {
		return nil, nil, false, err
	}
	onClaim = make(map[uuid.UUID]bool, len(plan.Contributions))
	for personID := range plan.Contributions {
		onClaim[personID] = true
	}
	return claim, onClaim, true, nil
}

// GetClaimCoBuyerCandidates lists the people the caller may put on the claim
// of a wish they organize (GET /wishes/:wish_id/claim/candidates), by name,
// as claimCoBuyerCandidates picks them.
func GetClaimCoBuyerCandidates(context *gin.Context) {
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

	// The same answer as everywhere else for someone who can't see their
	// claim, so the list says nothing about it to them.
	overview, err := claimOverviewForWish(userID, wishID)
	if err != nil {
		logger.Log.Error("Failed to get the claim of wish '" + wishID.String() + "'. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the people you can add."})
		context.Abort()
		return
	} else if overview == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You haven't claimed this wish."})
		context.Abort()
		return
	}

	claim, onClaim, organizes, err := organizedClaim(userID, wishID)
	if err != nil {
		logger.Log.Error("Failed to get the claim of wish '" + wishID.String() + "'. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the people you can add."})
		context.Abort()
		return
	} else if claim == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You haven't claimed this wish."})
		context.Abort()
		return
	} else if !organizes {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Only the person who organizes this claim can change it."})
		context.Abort()
		return
	}

	candidates, err := claimCoBuyerCandidates(userID, wishID, claim.ID, onClaim)
	if err != nil {
		logger.Log.Error("Failed to list who can join the claim of wish '" + wishID.String() + "'. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the people you can add."})
		context.Abort()
		return
	}
	context.JSON(http.StatusOK, gin.H{"message": "People retrieved.", "users": candidates.Users, "adding_closed": candidates.Closed})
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

	if request.Progress == nil && request.Note == nil && request.Contribution == nil && !request.ClearContribution &&
		request.Price == nil && !request.ClearPrice && len(request.Contributions) == 0 &&
		request.Quantity == nil && request.OpenToJoin == nil && len(request.AddParticipants) == 0 && len(request.RemoveParticipants) == 0 {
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

	if message, field := claimPlanRequestError(request, userID); message != "" {
		context.JSON(http.StatusBadRequest, gin.H{"error": message, "field": field})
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

	// Only the organizer may add anyone, and only someone they could find
	// in the list GetClaimCoBuyerCandidates gives them. The database checks
	// again, under the claim's lock, that nobody added is on a claim of the
	// wish already.
	refuseIfOtherClaims := false
	if len(request.AddParticipants) > 0 {
		claim, onClaim, organizes, err := organizedClaim(userID, wishID)
		if err != nil {
			logger.Log.Error("Failed to get the claim of wish '" + wishID.String() + "'. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update the plan."})
			context.Abort()
			return
		} else if claim == nil {
			context.JSON(http.StatusBadRequest, gin.H{"error": "You haven't claimed this wish."})
			context.Abort()
			return
		} else if !organizes {
			context.JSON(http.StatusBadRequest, gin.H{"error": "Only the person who organizes this claim can change it."})
			context.Abort()
			return
		}
		candidates, err := claimCoBuyerCandidates(userID, wishID, claim.ID, onClaim)
		if err != nil {
			logger.Log.Error("Failed to list who can join the claim of wish '" + wishID.String() + "'. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update the plan."})
			context.Abort()
			return
		} else if candidates.Closed {
			context.JSON(http.StatusBadRequest, gin.H{"error": cantAddToClaimMessage, "field": "participants"})
			context.Abort()
			return
		}
		// Whether adding is closed can change before the save, as someone
		// claims the wish; the database checks again under the claim's lock.
		refuseIfOtherClaims = candidates.ClaimersHidden
		allowed := make(map[uuid.UUID]bool, len(candidates.Users))
		for _, candidate := range candidates.Users {
			allowed[candidate.ID] = true
		}
		for _, personID := range request.AddParticipants {
			if !allowed[personID] {
				context.JSON(http.StatusBadRequest, gin.H{"error": cantAddToClaimMessage, "field": "participants"})
				context.Abort()
				return
			}
		}
	}

	contributions := make(map[uuid.UUID]*float64, len(request.Contributions))
	for _, change := range request.Contributions {
		contributions[change.UserID] = change.Amount
	}
	err = database.UpdateWishClaimPlan(wishID, userID, database.WishClaimPlanChange{
		Progress:            request.Progress,
		Note:                request.Note,
		Contribution:        request.Contribution,
		ClearContribution:   request.ClearContribution,
		Price:               request.Price,
		ClearPrice:          request.ClearPrice,
		Contributions:       contributions,
		Quantity:            request.Quantity,
		OpenToJoin:          request.OpenToJoin,
		AddParticipants:     request.AddParticipants,
		RemoveParticipants:  request.RemoveParticipants,
		RefuseIfOtherClaims: refuseIfOtherClaims,
	})
	if errors.Is(err, database.ErrAlreadyOnWishClaim) || errors.Is(err, database.ErrWishClaimAddingClosed) {
		// The same answer as for anyone else who can't be added, so it
		// doesn't tell the organizer who is buying the wish on a list that
		// hides its claimers.
		context.JSON(http.StatusBadRequest, gin.H{"error": cantAddToClaimMessage, "field": "participants"})
		context.Abort()
		return
	} else if errors.Is(err, database.ErrNotOnWishClaim) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "That person isn't on this claim."})
		context.Abort()
		return
	} else if errors.Is(err, database.ErrRemovingWishClaimOrganizer) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "To leave your own claim, unclaim it.", "field": "participants"})
		context.Abort()
		return
	} else if errors.Is(err, database.ErrWishClaimNotFound) {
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
	for _, personID := range request.AddParticipants {
		NotifyAddedToWishClaim(wishID, userID, personID)
	}
	for _, personID := range request.RemoveParticipants {
		NotifyRemovedFromWishClaim(wishID, userID, personID)
	}
	context.JSON(http.StatusOK, gin.H{"message": "Plan saved.", "claim": overview})
}

// cantAddToClaimMessage refuses to put someone on a claim, whatever the
// reason: they can't claim the wish, or are buying it on another claim.
var cantAddToClaimMessage = i18n.N("That person can't be added to this claim. They may not be able to claim this wish, or may be buying it already.")

// NotifyAddedToWishClaim e-mails, in the background and only when e-mail is
// set up, someone the organizer of a claim just put on it.
func NotifyAddedToWishClaim(wishID uuid.UUID, organizerID uuid.UUID, addedID uuid.UUID) {
	if config.ConfigFile.SMTPEnabled {
		go addedToClaimNotifier(wishID, organizerID, addedID)
	}
}

// addedToClaimNotifier is called once someone is put on a claim; tests
// replace it.
var addedToClaimNotifier = notifyAddedToClaim

// sendAddedToClaimMail sends the e-mail notifyAddedToClaim writes; tests
// replace it to see whom it names.
var sendAddedToClaimMail = utilities.SendSMTPAddedToClaim

// notifyAddedToClaim e-mails someone that the organizer of a claim put them
// on it.
func notifyAddedToClaim(wishID uuid.UUID, organizerID uuid.UUID, addedID uuid.UUID) {
	mail, ok := claimMailContext(wishID, organizerID, addedID)
	if !ok {
		return
	}
	if err := sendAddedToClaimMail(mail.recipient, mail.wish, mail.wishlist, mail.organizerName); err != nil {
		logger.Log.Error("Failed to e-mail someone added to a claim. Error: " + err.Error())
	}
}

// NotifyRemovedFromWishClaim e-mails, in the background and only when e-mail
// is set up, someone the organizer of a claim just took off it.
func NotifyRemovedFromWishClaim(wishID uuid.UUID, organizerID uuid.UUID, removedID uuid.UUID) {
	if config.ConfigFile.SMTPEnabled {
		go removedFromClaimNotifier(wishID, organizerID, removedID)
	}
}

// removedFromClaimNotifier is called once someone is taken off a claim;
// tests replace it.
var removedFromClaimNotifier = notifyRemovedFromClaim

// sendRemovedFromClaimMail sends the e-mail notifyRemovedFromClaim writes;
// tests replace it to see whom it names.
var sendRemovedFromClaimMail = utilities.SendSMTPRemovedFromClaim

// notifyRemovedFromClaim e-mails someone that the organizer of a claim took
// them off it.
func notifyRemovedFromClaim(wishID uuid.UUID, organizerID uuid.UUID, removedID uuid.UUID) {
	mail, ok := claimMailContext(wishID, organizerID, removedID)
	if !ok {
		return
	}
	if err := sendRemovedFromClaimMail(mail.recipient, mail.wish, mail.wishlist, mail.organizerName); err != nil {
		logger.Log.Error("Failed to e-mail someone taken off a claim. Error: " + err.Error())
	}
}

// claimMail is what an e-mail about someone put on or taken off a claim
// names.
type claimMail struct {
	recipient     models.User
	wish          models.WishObject
	wishlist      models.WishlistUser
	organizerName string
}

// claimMailContext gathers what an e-mail to personID about the organizer's
// claim of a wish names: a claimable list of the wish's that both of them
// see, as the organizer could only add them through one. ok is false, having
// logged why, when there is nothing to send.
func claimMailContext(wishID uuid.UUID, organizerID uuid.UUID, personID uuid.UUID) (mail claimMail, ok bool) {
	wish, err := database.GetWishByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get the wish of a claim someone was put on or taken off. Error: " + err.Error())
		return claimMail{}, false
	} else if wish == nil {
		return claimMail{}, false
	}

	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get the wishlists of a claim someone was put on or taken off. Error: " + err.Error())
		return claimMail{}, false
	}
	var shared *models.Wishlist
	for i := range wishlists {
		if wishlists[i].Claimable == nil || !*wishlists[i].Claimable {
			continue
		}
		both, err := sharesWishlist(organizerID, personID, wishlists[i:i+1])
		if err != nil {
			logger.Log.Error("Failed to check what the people on a claim can see. Error: " + err.Error())
			return claimMail{}, false
		} else if both {
			shared = &wishlists[i]
			break
		}
	}
	if shared == nil {
		return claimMail{}, false
	}

	organizer, err := database.GetUserProfile(organizerID)
	if err != nil {
		logger.Log.Error("Failed to get the organizer of a claim. Error: " + err.Error())
		return claimMail{}, false
	}
	recipient, err := database.GetAllUserInformation(personID)
	if err != nil {
		logger.Log.Error("Failed to get someone put on or taken off a claim. Error: " + err.Error())
		return claimMail{}, false
	}
	return claimMail{
		recipient:     recipient,
		wish:          models.WishObject{Name: wish.Name},
		wishlist:      models.WishlistUser{GormModel: models.GormModel{ID: shared.ID}, Name: shared.Name},
		organizerName: strings.TrimSpace(organizer.FirstName + " " + organizer.LastName),
	}, true
}
