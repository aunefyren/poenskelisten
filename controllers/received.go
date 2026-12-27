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
	"slices"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Once an occasion is over, whoever manages a wish says they got it, or still
// want it (#8, #180). Either ends the wish's claims, and must never tell them
// whether there were any: every endpoint here for the owner's side does and
// answers the same for a claimed and an unclaimed wish.

// EndWishClaims marks the wishes in got as received and makes those in
// stillWant claimable again, all or none; see database.ArchiveWishes. got
// holds how many of each wish were received, 0 for all of them; the rest stay
// wanted. database.ErrReceivedQuantity is returned for more than are wanted.
//
// The buyers of a wish still wanted are told by e-mail, and so are those who
// were buying one received for an occasion that hasn't been (see
// claimsOnOccasion), as they may be about to buy it. The web app
// and the MCP server's got_wish and still_want_wish all go through it;
// checking that the caller may change the wishes is up to them.
func EndWishClaims(got map[uuid.UUID]int, stillWant []uuid.UUID) error {
	received := make([]database.ReceivedWish, 0, len(got))
	// The wishes received in full, with the lists they were on until now.
	gone := map[uuid.UUID]receivedWish{}
	for wishID, quantity := range got {
		wish, err := database.GetWishByWishID(wishID)
		if err != nil {
			return err
		} else if wish == nil {
			return database.ErrWishNotFound
		}
		wanted := max(wish.Quantity, 1)
		if quantity < 0 || quantity > wanted {
			return database.ErrReceivedQuantity
		}
		wishlists, err := database.GetWishlistsByWishID(wishID)
		if err != nil {
			return err
		}
		entry := database.ReceivedWish{WishID: wishID}
		if quantity > 0 && quantity < wanted {
			entry.Quantity = quantity
			entry.PartID = uuid.New()
		} else {
			if entry.OnOccasion, err = claimsOnOccasion(wishID, wishlists); err != nil {
				return err
			}
			gone[wishID] = receivedWish{name: wish.Name, wishlists: wishlists}
		}
		received = append(received, entry)
	}

	copied := []uuid.UUID{}
	dropImages := func() {
		for _, partID := range copied {
			if err := deleteImageFiles(wishImageDir, partID); err != nil {
				logger.Log.Warn("Failed to delete the image copied for a wish that wasn't marked as received. Error: " + err.Error())
			}
		}
	}
	for _, entry := range received {
		if entry.Quantity == 0 {
			continue
		}
		if err := copyWishImage(entry.WishID, entry.PartID); err != nil {
			dropImages()
			return err
		}
		copied = append(copied, entry.PartID)
	}

	ended, err := database.ArchiveWishes(received, stillWant)
	if err != nil {
		dropImages()
		return err
	}
	// In the background and whether or not anyone is told, so how long the
	// answer takes says nothing about it.
	if config.ConfigFile.SMTPEnabled {
		if len(ended.WantedAgain) > 0 {
			go wishWantedAgainNotifier(ended.WantedAgain)
		}
		if len(gone) > 0 {
			go wishReceivedEarlyNotifier(gone, ended.ReceivedEarly)
		}
	}
	return nil
}

// claimsOnOccasion returns the live claims of a wish that were made for an
// occasion that has been: of its wishlists that someone on the claim can see,
// one has passed its date, the claim was made before that, and none is still
// to come. What its people bought is then taken to be what was received.
// Nothing says so of any other claim: a wish can be on last year's list and
// on this year's, or be claimed on a list long after its date.
func claimsOnOccasion(wishID uuid.UUID, wishlists []models.Wishlist) ([]uuid.UUID, error) {
	if !slices.ContainsFunc(wishlists, wishlistExpired) {
		return nil, nil
	}
	claims, err := database.GetWishClaimFromWish(wishID)
	if err != nil {
		return nil, err
	}
	onOccasion := []uuid.UUID{}
	for _, claim := range claims {
		seen := []models.Wishlist{}
		for _, wishlist := range wishlists {
			for _, participant := range claim.Participants {
				canView, err := userCanViewWishlist(participant.ID, wishlist.ID)
				if err != nil {
					return nil, err
				} else if canView {
					seen = append(seen, wishlist)
					break
				}
			}
		}
		madeBefore := func(wishlist models.Wishlist) bool {
			return wishlistExpired(wishlist) && claim.Since.Before(*wishlist.Date)
		}
		if wishOccasion(seen) == models.WishOccasionPast && slices.ContainsFunc(seen, madeBefore) {
			onOccasion = append(onOccasion, claim.ID)
		}
	}
	return onOccasion, nil
}

// receivedWish is a wish that was received, as its buyers knew it.
type receivedWish struct {
	name      string
	wishlists []models.Wishlist
}

// wishWantedAgainNotifier, wishReceivedEarlyNotifier, claimRestoredNotifier
// and claimResumedNotifier are called once a wish's claims have ended or come
// back; tests replace them.
var (
	wishWantedAgainNotifier   = notifyWishWantedAgain
	wishReceivedEarlyNotifier = notifyWishReceivedEarly
	claimRestoredNotifier     = notifyClaimRestored
	claimResumedNotifier      = notifyClaimResumed
)

// notifyWishWantedAgain e-mails the people who were on the claims of wishes
// that can be claimed again, by wish ID.
func notifyWishWantedAgain(buyers map[uuid.UUID][]uuid.UUID) {
	for wishID, people := range buyers {
		notifyWishBuyers(wishID, people, utilities.SendSMTPWishWantedAgain)
	}
}

// notifyWishReceivedEarly e-mails the people who were on the claims of
// wishes received before their occasion, so they don't buy them too. Nobody
// is told when a wish is received on its occasion: the e-mail would only make
// them wonder whether theirs arrived.
func notifyWishReceivedEarly(wishes map[uuid.UUID]receivedWish, buyers map[uuid.UUID][]uuid.UUID) {
	for wishID, wish := range wishes {
		sendToWishBuyers(wish.name, wish.wishlists, buyers[wishID], utilities.SendSMTPWishReceivedEarly)
	}
}

// notifyClaimRestored e-mails people whose claims of a wish are back, as it
// was marked as received by mistake.
func notifyClaimRestored(wishID uuid.UUID, people []uuid.UUID) {
	notifyWishBuyers(wishID, people, utilities.SendSMTPWishClaimRestored)
}

// notifyClaimResumed e-mails the others on a shared claim that is live again,
// as one of them is still giving the gift.
func notifyClaimResumed(wishID uuid.UUID, people []uuid.UUID) {
	notifyWishBuyers(wishID, people, utilities.SendSMTPWishClaimResumed)
}

// notifyWishBuyers is sendToWishBuyers for a wish on its lists.
func notifyWishBuyers(wishID uuid.UUID, people []uuid.UUID, send func(models.User, models.WishObject, models.WishlistUser) error) {
	if len(people) == 0 {
		return
	}
	wish, err := database.GetWishByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get a wish to e-mail its buyers about. Error: " + err.Error())
		return
	} else if wish == nil {
		return
	}
	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get the wishlists of a wish to e-mail its buyers about. Error: " + err.Error())
		return
	}
	sendToWishBuyers(wish.Name, wishlists, people, send)
}

// sendToWishBuyers sends each of people an e-mail about a wish, naming a
// claimable list of the wish's that they can see. Someone who sees none isn't
// told.
func sendToWishBuyers(wishName string, wishlists []models.Wishlist, people []uuid.UUID, send func(models.User, models.WishObject, models.WishlistUser) error) {
	for _, personID := range people {
		wishlist, err := firstWishlistUserCanView(personID, wishlists, true)
		if err != nil {
			logger.Log.Error("Failed to check what the buyer of a wish can see. Error: " + err.Error())
			continue
		} else if wishlist == nil {
			continue
		}
		buyer, err := database.GetAllUserInformation(personID)
		if err != nil {
			logger.Log.Error("Failed to get the buyer of a wish. Error: " + err.Error())
			continue
		}
		wishlistObject := models.WishlistUser{GormModel: models.GormModel{ID: wishlist.ID}, Name: wishlist.Name}
		if err := send(buyer, models.WishObject{Name: wishName}, wishlistObject); err != nil {
			logger.Log.Error("Failed to e-mail the buyer of a wish. Error: " + err.Error())
		}
	}
}

// GotWish marks a wish as received (POST /wishes/:id/got-it). It leaves every
// list for the "Received gifts" page. The body may say how many were received
// of a wish for several, in which case the rest stay on the lists.
func GotWish(context *gin.Context) {
	quantity := 0
	if context.Request.ContentLength != 0 {
		var request models.GotWishRequest
		if !bindJSON(context, &request) {
			return
		}
		if request.Quantity != nil {
			if *request.Quantity < 1 {
				refuseReceivedQuantity(context)
				return
			}
			quantity = *request.Quantity
		}
	}
	endClaimsOfWish(context, true, quantity)
}

// refuseReceivedQuantity answers a request to mark fewer than one of a wish
// as received, or more than are wanted.
func refuseReceivedQuantity(context *gin.Context) {
	context.JSON(http.StatusBadRequest, gin.H{"error": "You can't have received that many of this wish. Reload the page and try again.", "field": "quantity"})
	context.Abort()
}

// StillWantWish makes a wish claimable again (POST /wishes/:id/still-want).
func StillWantWish(context *gin.Context) {
	endClaimsOfWish(context, false, 0)
}

// endClaimsOfWish is GotWish and StillWantWish. Like deleting, both change
// the wish on every list it is on, so they take the right to change it on all
// of them. The answer lists the wishes left on the wishlist in the optional
// "wishlist" query, or on the wish's first one.
func endClaimsOfWish(context *gin.Context, got bool, quantity int) {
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
		saveEndedClaims(context, userID, answerWishlist.ID, map[uuid.UUID]int{wishID: quantity}, nil, i18n.N("Wish marked as received."))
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
	got := make(map[uuid.UUID]int, len(request.Got))
	for _, wishID := range request.Got {
		got[wishID] = 0
	}
	for wishID, quantity := range request.GotQuantities {
		if _, found := got[wishID]; !found || quantity < 1 {
			refuseReceivedQuantity(context)
			return
		}
		got[wishID] = quantity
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

	saveEndedClaims(context, userID, wishlistID, got, request.StillWant, i18n.N("Wishlist updated."))
}

// saveEndedClaims runs EndWishClaims and answers with message and the wishes
// left on the wishlist.
func saveEndedClaims(context *gin.Context, userID uuid.UUID, wishlistID uuid.UUID, got map[uuid.UUID]int, stillWant []uuid.UUID, message string) {
	if err := EndWishClaims(got, stillWant); errors.Is(err, database.ErrWishNotFound) {
		// Someone else deleted it, or marked it as received, just now.
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish."})
		context.Abort()
		return
	} else if errors.Is(err, database.ErrReceivedQuantity) {
		refuseReceivedQuantity(context)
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
	rest, _, err := restOfReceivedWish(wish)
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
		NeedsWishlist:   len(wishlists) == 0 && rest == nil,
		AddsToWish:      rest != nil && rest.Enabled,
		RestReceived:    rest != nil && !rest.Enabled,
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

// restOfReceivedWish returns the wish a received one was only some of and the
// live wishlists it is on, or was on when it was received itself. It returns
// nil when that wish, or every one of its lists, was deleted.
func restOfReceivedWish(wish models.Wish) (*models.Wish, []models.Wishlist, error) {
	if wish.ReceivedFromID == nil {
		return nil, nil, nil
	}
	rest, err := database.GetWishByWishID(*wish.ReceivedFromID)
	if err != nil {
		return nil, nil, err
	}
	var wishlists []models.Wishlist
	if rest != nil {
		wishlists, err = database.GetWishlistsByWishID(rest.ID)
	} else {
		var received models.Wish
		received, err = database.GetReceivedWish(*wish.ReceivedFromID)
		if errors.Is(err, database.ErrReceivedWishNotFound) {
			return nil, nil, nil
		} else if err != nil {
			return nil, nil, err
		}
		rest = &received
		wishlists, err = database.GetWishlistsOfReceivedWish(rest.ID)
	}
	if err != nil || len(wishlists) == 0 {
		return nil, nil, err
	}
	return rest, wishlists, nil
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
// (POST /wishes/:id/put-back), or adds it to the rest of the wish it was some
// of (see returnReceivedPart). A name another wish has taken since is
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

	rest, restWishlists, err := restOfReceivedWish(wish)
	if err != nil {
		logger.Log.Error("Failed to get the rest of a received wish. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get wish."})
		context.Abort()
		return
	} else if rest != nil {
		returnReceivedPart(context, userID, wish, *rest, restWishlists)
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

	if !requireNameFree(context, userID, wish, wishlists) {
		return
	}

	tell, err := database.PutBackWish(wish.ID, request.Undo, newWishlistID)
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
	if config.ConfigFile.SMTPEnabled {
		if request.Undo {
			go claimRestoredNotifier(wish.ID, tell)
		} else {
			go wishWantedAgainNotifier(map[uuid.UUID][]uuid.UUID{wish.ID: tell})
		}
	}

	context.JSON(http.StatusOK, gin.H{"message": "The wish is back on your wishlist.", "wishlist_id": wishlists[0].ID})
}

// requireNameFree checks that no other wish has taken the name of one about to
// be back on wishlists. Otherwise it answers the request and returns false.
func requireNameFree(context *gin.Context, userID uuid.UUID, wish models.Wish, wishlists []models.Wishlist) bool {
	for _, wishlist := range wishlists {
		unique, err := database.VerifyUniqueWishNameInWishlistExcludingWish(wish.Name, wishlist.ID, wish.ID)
		if err != nil {
			logger.Log.Error("Failed to verify wish name. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wish name."})
			context.Abort()
			return false
		} else if !unique {
			context.JSON(http.StatusBadRequest, gin.H{"error": nameTakenMessage(context, userID, wishlist.ID)})
			context.Abort()
			return false
		}
	}
	return true
}

// nameTakenMessage says which wishlist has another wish by the name of one to
// put back, if the user can see it, and what to do about it.
func nameTakenMessage(context *gin.Context, userID uuid.UUID, wishlistID uuid.UUID) string {
	canView, err := userCanViewWishlist(userID, wishlistID)
	if err == nil && canView {
		found, wishlist, err := database.GetWishlistByWishlistID(wishlistID)
		if err == nil && found {
			// The name is filled in here, so the message is translated here
			// too: the frontend can't look it up.
			return i18n.T(RequestLanguage(context), "“{wishlist}” already has a wish with that name. Rename that one first, then put this one back.", "wishlist", wishlist.Name)
		}
	}
	return i18n.N("There is already a wish with that name in that wishlist.")
}

// returnReceivedPart puts back a received wish that is some of rest, by
// wanting that many more of rest. When rest was received too, it is back on
// wishlists for that many alone; see database.ReturnReceivedPart. Either way
// one wish stands for them all, so its name never clashes with a part's.
func returnReceivedPart(context *gin.Context, userID uuid.UUID, part models.Wish, rest models.Wish, wishlists []models.Wishlist) {
	editsAll, _, err := wishEditRights(userID, wishlists)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist access. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify wishlist access."})
		context.Abort()
		return
	} else if !editsAll {
		context.JSON(http.StatusBadRequest, gin.H{"error": "This wish is also on wishlists you can't change."})
		context.Abort()
		return
	}
	if !rest.Enabled && !requireNameFree(context, userID, rest, wishlists) {
		return
	}
	tell, err := database.ReturnReceivedPart(part.ID, rest.ID, MaxWishQuantity)
	if errors.Is(err, database.ErrReceivedWishNotFound) || errors.Is(err, database.ErrWishNotFound) {
		// Someone else changed one of them just now.
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find wish."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to add wish '" + part.ID.String() + "' back to '" + rest.ID.String() + "'. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to put the wish back."})
		context.Abort()
		return
	}
	if rest.Enabled {
		cleanUpAfterReceivedWish(part.ID)
	} else if config.ConfigFile.SMTPEnabled {
		go wishWantedAgainNotifier(map[uuid.UUID][]uuid.UUID{rest.ID: tell})
	}
	context.JSON(http.StatusOK, gin.H{"message": "The wish is back on your wishlist.", "wishlist_id": wishlists[0].ID})
}

// cleanUpAfterReceivedWish removes the categories only a received wish kept,
// and its image. The wish is gone, so failures are logged, not fatal.
func cleanUpAfterReceivedWish(wishID uuid.UUID) {
	placements, err := database.GetWishPlacements(wishID)
	if err != nil {
		logger.Log.Error("Failed to get the categories of a deleted wish. Error: " + err.Error())
	}
	for _, placement := range placements {
		if placement.CategoryID != nil {
			CleanupWishCategoryIfEmpty(*placement.CategoryID)
		}
	}
	if err := DeleteWishImage(wishID); err != nil {
		logger.Log.Error("Failed to delete image of deleted wish. Error: " + err.Error())
	}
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

	cleanUpAfterReceivedWish(wish.ID)
	context.JSON(http.StatusOK, gin.H{"message": "Wish deleted."})
}

// GetGivenGifts lists the caller's archived claims (GET /claims/given),
// latest first: the gifts they gave, and those only they can say about (see
// models.WishClaim.CountsAsGiven).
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

	// Only a wish still wanted, on a list the user sees, can be claimed again,
	// and not by someone who has come to manage it: they mustn't learn from
	// this whether others have claimed it.
	if !claim.CanResume() {
		return object, nil
	}
	manages, err := database.UserManagesAnyWishlistOfWish(userID, claim.WishID)
	if err != nil {
		return models.ArchivedClaimObject{}, err
	} else if manages {
		return object, nil
	}
	current, err := database.GetWishlistsByWishID(claim.WishID)
	if err != nil {
		return models.ArchivedClaimObject{}, err
	}
	wishlist, err := firstWishlistUserCanView(userID, current, true)
	if err != nil {
		return models.ArchivedClaimObject{}, err
	} else if wishlist == nil {
		return object, nil
	}
	object.Wishlist = &models.ClaimWishlistObject{
		ID:      wishlist.ID,
		Name:    wishlist.Name,
		Date:    wishlist.Date,
		Expires: wishlist.Expires == nil || *wishlist.Expires,
	}
	left, err := database.UnclaimedUnitsOfWish(claim.WishID)
	if err != nil {
		return models.ArchivedClaimObject{}, err
	}
	live, err := database.GetLiveClaimOfUser(claim.WishID, userID)
	if err != nil {
		return models.ArchivedClaimObject{}, err
	}
	object.CanRestore = left > 0 && live == nil
	return object, nil
}

// RestoreWishClaim makes the caller's claim of a wish still wanted, the
// body's "claim_id", live again with its plan
// (POST /wishes/:id/claim/restore), for a gift they are still giving. The
// caller must be able to claim the wish, so every check RegisterWishClaim
// makes applies. Anyone buying it with them is told by e-mail.
func RestoreWishClaim(context *gin.Context) {
	userID, wishID, request, wishlistObject, ok := checkClaimRequest(context)
	if !ok {
		return
	} else if request.ClaimID == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse claim ID."})
		context.Abort()
		return
	}

	others, err := database.RestoreWishClaim(wishID, *request.ClaimID, userID)
	if errors.Is(err, database.ErrAlreadyOnWishClaim) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You have already claimed this wish."})
		context.Abort()
		return
	} else if errors.Is(err, database.ErrWishAlreadyClaimed) {
		context.JSON(http.StatusBadRequest, gin.H{"error": unitsUnavailableMessage(context, err)})
		context.Abort()
		return
	} else if errors.Is(err, database.ErrArchivedClaimNotFound) || errors.Is(err, database.ErrClaimedWishNotFound) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find that gift. Reload the page and try again."})
		context.Abort()
		return
	} else if err != nil {
		logger.Log.Error("Failed to restore claim. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save your answer."})
		context.Abort()
		return
	}
	// Those buying it with the caller may have lost sight of the wish.
	releaseLostClaims(wishID)
	if config.ConfigFile.SMTPEnabled && len(others) > 0 {
		back := []uuid.UUID{}
		for _, personID := range others {
			if live, err := database.GetLiveClaimOfUser(wishID, personID); err != nil {
				logger.Log.Error("Failed to check who is back on a claim. Error: " + err.Error())
			} else if live != nil && live.ID == *request.ClaimID {
				back = append(back, personID)
			}
		}
		go claimResumedNotifier(wishID, back)
	}

	respondToClaimChange(context, http.StatusOK, i18n.N("The gift is back among your claims."), request, wishlistObject.ID, userID)
}

// ConfirmGivenGift says the caller gave the gift on one of their archived
// claims (POST /claims/:id/given).
func ConfirmGivenGift(context *gin.Context) {
	answerForArchivedClaim(context, database.ConfirmClaimGiven, i18n.N("Gift added to your given gifts."))
}

// RemoveGivenGift takes one of the caller's archived claims off their "My
// claims" page (DELETE /claims/:id).
func RemoveGivenGift(context *gin.Context) {
	answerForArchivedClaim(context, database.DismissArchivedClaim, i18n.N("Gift removed."))
}

// UndoGiftAnswer takes back the caller's last answer about one of their
// archived claims, ConfirmGivenGift or RemoveGivenGift
// (POST /claims/:id/undo-answer).
func UndoGiftAnswer(context *gin.Context) {
	answerForArchivedClaim(context, database.UndoArchivedClaimAnswer, i18n.N("Your answer was undone."))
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
	if err := change(claimID, userID); errors.Is(err, database.ErrAlreadyOnWishClaim) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You have already claimed this wish."})
		context.Abort()
		return
	} else if errors.Is(err, database.ErrArchivedClaimNotFound) {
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
