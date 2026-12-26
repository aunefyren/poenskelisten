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
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Once an occasion is over, whoever manages a wish says they got it, or still
// want it (#8, #180). Either ends the wish's claims, and must never tell them
// whether there were any: every endpoint here for the owner's side does and
// answers the same for a claimed and an unclaimed wish.

// EndWishClaims marks the wishes in got as received and makes those in
// stillWant claimable again, all or none; see database.ArchiveWishes. Those
// who had claimed a wish still wanted are told by e-mail. The web app and the
// MCP server's got_wish and still_want_wish both go through it; checking that
// the caller may change the wishes is up to them.
func EndWishClaims(got []uuid.UUID, stillWant []uuid.UUID) error {
	buyers, err := database.ArchiveWishes(got, stillWant)
	if err != nil {
		return err
	}
	// In the background and whether or not anyone is told, so how long the
	// answer takes says nothing about it.
	if config.ConfigFile.SMTPEnabled && len(stillWant) > 0 {
		go wishWantedAgainNotifier(buyers)
	}
	return nil
}

// wishWantedAgainNotifier is called once claims of wishes still wanted are
// archived; tests replace it.
var wishWantedAgainNotifier = notifyWishWantedAgain

// notifyWishWantedAgain e-mails the people who were on the claims of wishes
// that can be claimed again, by wish ID, naming a claimable list of the
// wish's that they can see. Nobody is told when a wish is received: the
// e-mail would only make them wonder whether theirs arrived.
func notifyWishWantedAgain(buyers map[uuid.UUID][]uuid.UUID) {
	for wishID, people := range buyers {
		if len(people) == 0 {
			continue
		}
		wish, err := database.GetWishByWishID(wishID)
		if err != nil {
			logger.Log.Error("Failed to get a wish that is wanted again. Error: " + err.Error())
			continue
		} else if wish == nil {
			continue
		}
		wishlists, err := database.GetWishlistsByWishID(wishID)
		if err != nil {
			logger.Log.Error("Failed to get the wishlists of a wish that is wanted again. Error: " + err.Error())
			continue
		}
		for _, personID := range people {
			wishlist, err := firstWishlistUserCanView(personID, wishlists, true)
			if err != nil {
				logger.Log.Error("Failed to check what the buyer of a wish that is wanted again can see. Error: " + err.Error())
				continue
			} else if wishlist == nil {
				continue
			}
			buyer, err := database.GetAllUserInformation(personID)
			if err != nil {
				logger.Log.Error("Failed to get the buyer of a wish that is wanted again. Error: " + err.Error())
				continue
			}
			wishlistObject := models.WishlistUser{GormModel: models.GormModel{ID: wishlist.ID}, Name: wishlist.Name}
			if err := utilities.SendSMTPWishWantedAgain(buyer, models.WishObject{Name: wish.Name}, wishlistObject); err != nil {
				logger.Log.Error("Failed to e-mail the buyer of a wish that is wanted again. Error: " + err.Error())
			}
		}
	}
}

// GotWish marks a wish as received (POST /wishes/:id/got-it). It leaves every
// list for the "Received gifts" page.
func GotWish(context *gin.Context) {
	endClaimsOfWish(context, true)
}

// StillWantWish makes a wish claimable again (POST /wishes/:id/still-want).
func StillWantWish(context *gin.Context) {
	endClaimsOfWish(context, false)
}

// endClaimsOfWish is GotWish and StillWantWish. Like deleting, both change
// the wish on every list it is on, so they take the right to change it on all
// of them. The answer lists the wishes left on the wishlist in the optional
// "wishlist" query, or on the wish's first one.
func endClaimsOfWish(context *gin.Context, got bool) {
	userID, ok := callerID(context)
	if !ok {
		return
	}
	wishID, ok := pathID(context, "wish_id", i18n.N("Failed to parse wish ID."))
	if !ok {
		return
	}
	requestedWishlistID, err := optionalQueryID(context, "wishlist")
	if err != nil {
		logger.Log.Error("Failed to parse wishlist ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wishlist ID."})
		context.Abort()
		return
	}

	wishlists, ok := wishlistsOfChangeableWish(context, userID, wishID)
	if !ok {
		return
	}
	answerWishlist := wishlists[0]
	if requestedWishlistID != nil {
		var found bool
		if answerWishlist, found = findWishlist(wishlists, *requestedWishlistID); !found {
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish on that wishlist."})
			context.Abort()
			return
		}
	}

	if got {
		saveEndedClaims(context, userID, answerWishlist.ID, []uuid.UUID{wishID}, nil, i18n.N("Wish marked as received."))
	} else {
		saveEndedClaims(context, userID, answerWishlist.ID, nil, []uuid.UUID{wishID}, i18n.N("The wish can be claimed again."))
	}
}

// AfterOccasion says what became of several wishes on a wishlist at once
// (POST /wishlists/:id/after-occasion). It is refused whole when any of them
// isn't on the list, or can't be changed by the caller everywhere it is.
func AfterOccasion(context *gin.Context) {
	var request models.AfterOccasionRequest
	if !bindJSON(context, &request) {
		return
	}
	userID, ok := callerID(context)
	if !ok {
		return
	}
	wishlistID, ok := pathID(context, "wishlist_id", i18n.N("Failed to parse wishlist ID."))
	if !ok {
		return
	}

	chosen := map[uuid.UUID]bool{}
	wishIDs := append(append([]uuid.UUID{}, request.Got...), request.StillWant...)
	if len(wishIDs) == 0 {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Choose what became of at least one wish."})
		context.Abort()
		return
	}
	for _, wishID := range wishIDs {
		if wishID == uuid.Nil {
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse wish ID."})
			context.Abort()
			return
		} else if chosen[wishID] {
			context.JSON(http.StatusBadRequest, gin.H{"error": "Each wish can only be listed once."})
			context.Abort()
			return
		}
		chosen[wishID] = true
	}

	// Checked first, so someone who may not change the list learns nothing
	// about which wishes are on it.
	canEdit, err := userCanEditWishlist(userID, wishlistID)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist access. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist access."})
		context.Abort()
		return
	} else if !canEdit {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are not an owner or collaborator of this wishlist."})
		context.Abort()
		return
	}
	for _, wishID := range wishIDs {
		wishlists, ok := wishlistsOfChangeableWish(context, userID, wishID)
		if !ok {
			return
		} else if _, found := findWishlist(wishlists, wishlistID); !found {
			context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish on that wishlist."})
			context.Abort()
			return
		}
	}

	saveEndedClaims(context, userID, wishlistID, request.Got, request.StillWant, i18n.N("Wishlist updated."))
}

// saveEndedClaims runs EndWishClaims and answers with message and the wishes
// left on the wishlist.
func saveEndedClaims(context *gin.Context, userID uuid.UUID, wishlistID uuid.UUID, got []uuid.UUID, stillWant []uuid.UUID, message string) {
	if err := EndWishClaims(got, stillWant); errors.Is(err, database.ErrWishNotFound) {
		// Someone else deleted it, or marked it as received, just now.
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to update wishes after an occasion. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update wish."})
		context.Abort()
		return
	}

	wishObjects, ok := wishesOnWishlistForResponse(context, wishlistID, userID)
	if !ok {
		return
	}
	context.JSON(http.StatusOK, gin.H{"message": message, "wishes": wishObjects})
}

// wishlistsOfChangeableWish returns the wishlists of a wish the user may
// change on all of them, of which there is at least one. Otherwise it answers
// the request and returns false.
func wishlistsOfChangeableWish(context *gin.Context, userID uuid.UUID, wishID uuid.UUID) ([]models.Wishlist, bool) {
	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get the wishlists of the wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the wishlists of the wish."})
		context.Abort()
		return nil, false
	} else if len(wishlists) == 0 {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish."})
		context.Abort()
		return nil, false
	}

	editsAll, editsAny, err := wishEditRights(userID, wishlists)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist access. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist access."})
		context.Abort()
		return nil, false
	} else if !editsAny {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You are not an owner or collaborator of this wishlist."})
		context.Abort()
		return nil, false
	} else if !editsAll {
		context.JSON(http.StatusBadRequest, gin.H{"error": "This wish is also on wishlists you can't change."})
		context.Abort()
		return nil, false
	}
	return wishlists, true
}

// receivedWishAccess works out what a user may do with a received wish: see
// it, as its owner or someone who manages a list it was on, and change it,
// which takes managing every one of those lists, or owning the wish when they
// are all gone. wishlists are the live ones it was on.
func receivedWishAccess(userID uuid.UUID, wish models.Wish) (canSee bool, canChange bool, wishlists []models.Wishlist, err error) {
	wishlists, err = database.GetWishlistsOfReceivedWish(wish.ID)
	if err != nil {
		return false, false, nil, err
	}
	owns := wish.OwnerID == userID
	if len(wishlists) == 0 {
		return owns, owns, wishlists, nil
	}
	editsAll, editsAny, err := wishEditRights(userID, wishlists)
	if err != nil {
		return false, false, nil, err
	}
	return owns || editsAny, editsAll, wishlists, nil
}

// GetReceivedWishes lists the wishes on the caller's "Received gifts" page
// (GET /wishes/received), latest first.
func GetReceivedWishes(context *gin.Context) {
	userID, ok := callerID(context)
	if !ok {
		return
	}
	fail := func(err error) {
		logger.Log.Error("Failed to get received wishes. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get your received gifts."})
		context.Abort()
	}

	wishes, err := database.GetReceivedWishes(userID)
	if err != nil {
		fail(err)
		return
	}
	received := make([]models.ReceivedWishObject, 0, len(wishes))
	for _, wish := range wishes {
		object, err := receivedWishObject(userID, wish)
		if err != nil {
			fail(err)
			return
		}
		received = append(received, object)
	}
	context.JSON(http.StatusOK, gin.H{"message": "Received gifts retrieved.", "wishes": received})
}

func receivedWishObject(userID uuid.UUID, wish models.Wish) (models.ReceivedWishObject, error) {
	_, canChange, wishlists, err := receivedWishAccess(userID, wish)
	if err != nil {
		return models.ReceivedWishObject{}, err
	}
	owner, err := personName(wish.OwnerID)
	if err != nil {
		return models.ReceivedWishObject{}, err
	}
	image, err := CheckIfWishImageExists(wish.ID)
	if err != nil {
		logger.Log.Warn("Failed to check if wish'" + wish.ID.String() + "' had image. Setting to false. Error: " + err.Error())
		image = false
	}

	object := models.ReceivedWishObject{
		ID:              wish.ID,
		Name:            wish.Name,
		Note:            wish.Note,
		Price:           wish.Price,
		URL:             wish.URL,
		Image:           image,
		Quantity:        max(wish.Quantity, 1),
		Owner:           owner,
		ReceivedAt:      *wish.ReceivedAt,
		Wishlists:       []models.WishlistMinimal{},
		CanChange:       canChange,
		NeedsWishlist:   len(wishlists) == 0,
		Currency:        config.ConfigFile.PoenskelistenCurrency,
		CurrencyPadding: config.ConfigFile.PoenskelistenCurrencyPad,
		CurrencyLeft:    config.ConfigFile.PoenskelistenCurrencyLeft,
	}
	for _, wishlist := range wishlists {
		canView, err := userCanViewWishlist(userID, wishlist.ID)
		if err != nil {
			return models.ReceivedWishObject{}, err
		} else if canView {
			object.Wishlists = append(object.Wishlists, models.WishlistMinimal{ID: wishlist.ID, Name: wishlist.Name})
		}
	}
	return object, nil
}

// personName returns a user's ID and name, or "Hidden User" for someone whose
// account is deleted.
func personName(userID uuid.UUID) (models.UserMinimal, error) {
	user, err := database.GetUserProfile(userID)
	if errors.Is(err, database.ErrUserNotFound) {
		return models.UserMinimal{FirstName: "Hidden", LastName: "User"}, nil
	} else if err != nil {
		return models.UserMinimal{}, err
	}
	return models.UserMinimal{GormModel: user.GormModel, FirstName: user.FirstName, LastName: user.LastName}, nil
}

// loadChangeableReceivedWish returns the received wish a request is about and
// the live wishlists it was on. When there is none the user may change, it
// answers the request and returns false; someone who can't see the wish
// learns nothing about it.
func loadChangeableReceivedWish(context *gin.Context) (userID uuid.UUID, wish models.Wish, wishlists []models.Wishlist, ok bool) {
	userID, ok = callerID(context)
	if !ok {
		return
	}
	wishID, ok := pathID(context, "wish_id", i18n.N("Failed to parse wish ID."))
	if !ok {
		return
	}

	wish, err := database.GetReceivedWish(wishID)
	var canSee, canChange bool
	if err == nil {
		canSee, canChange, wishlists, err = receivedWishAccess(userID, wish)
	}
	if err != nil && !errors.Is(err, database.ErrReceivedWishNotFound) {
		logger.Log.Error("Failed to get received wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wish."})
		context.Abort()
		return userID, wish, nil, false
	} else if !canSee {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish."})
		context.Abort()
		return userID, wish, nil, false
	} else if !canChange {
		context.JSON(http.StatusBadRequest, gin.H{"error": "This wish is also on wishlists you can't change."})
		context.Abort()
		return userID, wish, nil, false
	}
	return userID, wish, wishlists, true
}

// PutBackWish puts a received wish back on its wishlists
// (POST /wishes/:id/put-back). A name another wish has taken since is
// refused.
func PutBackWish(context *gin.Context) {
	var request models.PutBackWishRequest
	if !bindJSON(context, &request) {
		return
	}
	userID, wish, wishlists, ok := loadChangeableReceivedWish(context)
	if !ok {
		return
	}

	// The wish goes back on the lists it was on. Another is only asked for,
	// and used, when those are all gone.
	var newWishlistID *uuid.UUID
	if len(wishlists) == 0 {
		if request.WishlistID == nil || *request.WishlistID == uuid.Nil {
			context.JSON(http.StatusBadRequest, gin.H{"error": "The wishlist this wish was on is gone. Choose another one for it.", "field": "wishlist_id"})
			context.Abort()
			return
		}
		canEdit, err := userCanEditWishlist(userID, *request.WishlistID)
		if err != nil {
			logger.Log.Error("Failed to verify wishlist access. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist access."})
			context.Abort()
			return
		} else if !canEdit {
			context.JSON(http.StatusBadRequest, gin.H{"error": "You are not an owner or collaborator of that wishlist.", "field": "wishlist_id"})
			context.Abort()
			return
		}
		newWishlistID = request.WishlistID
		wishlists = []models.Wishlist{{GormModel: models.GormModel{ID: *newWishlistID}}}
	}

	for _, wishlist := range wishlists {
		unique, err := database.VerifyUniqueWishNameInWishlistExcludingWish(wish.Name, wishlist.ID, wish.ID)
		if err != nil {
			logger.Log.Error("Failed to verify wish name. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wish name."})
			context.Abort()
			return
		} else if !unique {
			context.JSON(http.StatusBadRequest, gin.H{"error": "There is already a wish with that name in that wishlist."})
			context.Abort()
			return
		}
	}

	err := database.PutBackWish(wish.ID, request.Undo, newWishlistID)
	if errors.Is(err, database.ErrReceivedWishNotFound) || errors.Is(err, database.ErrWishAlreadyOnWishlist) {
		// Someone else put it back just now.
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to put wish '" + wish.ID.String() + "' back. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to put the wish back."})
		context.Abort()
		return
	}
	// Those on a restored claim may have lost sight of the wish meanwhile.
	releaseLostClaims(wish.ID)

	context.JSON(http.StatusOK, gin.H{"message": "The wish is back on your wishlist.", "wishlist_id": wishlists[0].ID})
}

// DeleteReceivedWish deletes a received wish for good
// (DELETE /wishes/:id/received).
func DeleteReceivedWish(context *gin.Context) {
	_, wish, _, ok := loadChangeableReceivedWish(context)
	if !ok {
		return
	}
	if err := database.DeleteReceivedWish(wish.ID); errors.Is(err, database.ErrReceivedWishNotFound) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to delete received wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete wish."})
		context.Abort()
		return
	}

	// The wish is gone, so what it leaves behind is logged, not fatal.
	placements, err := database.GetWishPlacements(wish.ID)
	if err != nil {
		logger.Log.Error("Failed to get the categories of a deleted wish. Error: " + err.Error())
	}
	for _, placement := range placements {
		if placement.CategoryID != nil {
			CleanupWishCategoryIfEmpty(*placement.CategoryID)
		}
	}
	if err := DeleteWishImage(wish.ID); err != nil {
		logger.Log.Error("Failed to delete image of deleted wish. Error: " + err.Error())
	}
	context.JSON(http.StatusOK, gin.H{"message": "Wish deleted."})
}

// GetGivenGifts lists the caller's archived claims (GET /claims/given),
// latest first: the gifts they gave, and those only they can say about, as
// they hadn't got further than planning, or had bought a gift that is wanted
// again.
func GetGivenGifts(context *gin.Context) {
	userID, ok := callerID(context)
	if !ok {
		return
	}
	fail := func(err error) {
		logger.Log.Error("Failed to get the gifts a user gave. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the gifts you've given."})
		context.Abort()
	}

	claims, err := database.GetArchivedClaimsOfUser(userID)
	if err != nil {
		fail(err)
		return
	}
	claimObjects, err := database.GetWishClaimObjects(claims)
	if err != nil {
		fail(err)
		return
	}
	given := []models.ArchivedClaimObject{}
	unanswered := []models.ArchivedClaimObject{}
	for _, claim := range claims {
		claimObject, found := claimObjects[claim.ID]
		if !found {
			continue
		}
		object, err := archivedClaimObject(userID, claim, claimObject)
		if err != nil {
			fail(err)
			return
		}
		if claim.CountsAsGiven() {
			given = append(given, object)
		} else {
			unanswered = append(unanswered, object)
		}
	}
	context.JSON(http.StatusOK, gin.H{"message": "Given gifts retrieved.", "given": given, "unanswered": unanswered})
}

// archivedClaimObject shows an archived claim to someone on it. A co-buyer is
// only named while the two share one of the wish's lists, as on a live claim.
func archivedClaimObject(userID uuid.UUID, claim models.WishClaim, claimObject models.WishClaimObject) (models.ArchivedClaimObject, error) {
	ownerID, err := database.GetOwnerIDOfWish(claim.WishID)
	if err != nil {
		return models.ArchivedClaimObject{}, err
	}
	owner, err := personName(ownerID)
	if err != nil {
		return models.ArchivedClaimObject{}, err
	}
	wishlists, err := database.GetWishlistsOfReceivedWish(claim.WishID)
	if err != nil {
		return models.ArchivedClaimObject{}, err
	}

	mask := func(person models.UserMinimal) (models.UserMinimal, error) {
		if person.ID == userID {
			return person, nil
		}
		shares, err := sharesWishlist(userID, person.ID, wishlists)
		if err != nil {
			return models.UserMinimal{}, err
		} else if !shares {
			// The frontend recognizes someone hidden by exactly this name.
			return models.UserMinimal{FirstName: "Hidden", LastName: "User"}, nil
		}
		return person, nil
	}
	plan, err := maskedClaimPlan(claimObject, mask)
	if err != nil {
		return models.ArchivedClaimObject{}, err
	}
	claimObject.Plan = &plan
	if claimObject.User, err = mask(claimObject.User); err != nil {
		return models.ArchivedClaimObject{}, err
	}
	participants := make([]models.UserMinimal, 0, len(claimObject.Participants))
	for _, participant := range claimObject.Participants {
		masked, err := mask(participant)
		if err != nil {
			return models.ArchivedClaimObject{}, err
		}
		participants = append(participants, masked)
	}
	claimObject.Participants = participants

	object := models.ArchivedClaimObject{
		Wish: models.WishObject{
			GormModel:       models.GormModel{ID: claim.WishID},
			Name:            claim.WishName,
			Price:           claim.WishPrice,
			Owner:           models.User{GormModel: owner.GormModel, FirstName: owner.FirstName, LastName: owner.LastName},
			Collaborators:   []models.WishlistCollaboratorObject{},
			Wishlists:       []models.WishlistMinimal{},
			WishClaim:       []models.WishClaimObject{claimObject},
			Quantity:        claim.Quantity,
			ClaimedQuantity: claim.Quantity,
			Currency:        config.ConfigFile.PoenskelistenCurrency,
			CurrencyPadding: config.ConfigFile.PoenskelistenCurrencyPad,
			CurrencyLeft:    config.ConfigFile.PoenskelistenCurrencyLeft,
		},
		Reason: claim.ArchiveReason,
	}
	if claim.ArchivedAt != nil {
		object.ArchivedAt = *claim.ArchivedAt
	}

	// Only a wish still wanted, on a list the user sees, can be claimed again.
	if claim.ArchiveReason == models.WishClaimWishWantedAgain {
		current, err := database.GetWishlistsByWishID(claim.WishID)
		if err != nil {
			return models.ArchivedClaimObject{}, err
		}
		wishlist, err := firstWishlistUserCanView(userID, current, true)
		if err != nil {
			return models.ArchivedClaimObject{}, err
		} else if wishlist != nil {
			object.Wishlist = &models.ClaimWishlistObject{
				ID:      wishlist.ID,
				Name:    wishlist.Name,
				Date:    wishlist.Date,
				Expires: wishlist.Expires == nil || *wishlist.Expires,
			}
		}
	}
	return object, nil
}

// ConfirmGivenGift says the caller gave the gift on one of their archived
// claims (POST /claims/:id/given).
func ConfirmGivenGift(context *gin.Context) {
	answerForArchivedClaim(context, database.ConfirmClaimGiven, i18n.N("Gift added to your given gifts."))
}

// RemoveGivenGift takes one of the caller's archived claims off their "My
// claims" page (DELETE /claims/:id).
func RemoveGivenGift(context *gin.Context) {
	answerForArchivedClaim(context, database.LeaveArchivedClaim, i18n.N("Gift removed."))
}

func answerForArchivedClaim(context *gin.Context, change func(claimID uuid.UUID, userID uuid.UUID) error, message string) {
	userID, ok := callerID(context)
	if !ok {
		return
	}
	claimID, ok := pathID(context, "claim_id", i18n.N("Failed to parse claim ID."))
	if !ok {
		return
	}
	if err := change(claimID, userID); errors.Is(err, database.ErrArchivedClaimNotFound) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find that gift. Reload the page and try again."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to change an archived claim. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save your answer."})
		context.Abort()
		return
	}
	context.JSON(http.StatusOK, gin.H{"message": message})
}

// callerID returns the signed-in user, or answers the request and returns
// false.
func callerID(context *gin.Context) (uuid.UUID, bool) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Error("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return uuid.Nil, false
	}
	return userID, true
}

// pathID parses an ID in the request's path, or answers the request with
// message and returns false.
func pathID(context *gin.Context, name string, message string) (uuid.UUID, bool) {
	id, err := utilities.ParseID(context.Param(name))
	if err != nil {
		logger.Log.Error(message + " Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": message})
		context.Abort()
		return uuid.Nil, false
	}
	return id, true
}
