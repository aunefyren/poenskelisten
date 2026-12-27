package mcpserver

import (
	"aunefyren/poenskelisten/controllers"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/logger"
	"aunefyren/poenskelisten/models"
	"aunefyren/poenskelisten/utilities"
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The write tools hold wishes to the same rules as the web app's wish endpoints
// (controllers/wish.go), so a wish added by an assistant can't be one the web
// app would have refused: only the wishlist's owner or a collaborator may change
// it, a name has at least five characters and is unique on its wishlist, a link
// is an absolute http(s) URL, and text shown to other users carries no markup
// characters. They are stricter than the web app in a few places, where the
// web app is to follow (#174): a name's length counts characters rather than
// bytes, names are unique ignoring case, and a price can't be negative.

const scopeWishlistsWrite = "mcp:wishlists.write"

type addWishArgs struct {
	WishlistID string   `json:"wishlist_id" jsonschema:"the ID of the wishlist to add the wish to (from list_wishlists)"`
	Name       string   `json:"name" jsonschema:"the name of the wish: at least five characters, and not already used on this wishlist (ignoring case)"`
	Note       string   `json:"note,omitempty" jsonschema:"an optional note, such as a size or a colour"`
	URL        string   `json:"url,omitempty" jsonschema:"an optional http or https link to the item"`
	Price      *float64 `json:"price,omitempty" jsonschema:"an optional price, zero or more"`
	Quantity   *int     `json:"quantity,omitempty" jsonschema:"how many of this the owner wants, from 1 to 99; defaults to 1. The name should describe one of them: 3 of 'Set of four socks' is three sets"`
}

type updateWishArgs struct {
	WishID     string   `json:"wish_id" jsonschema:"the ID of the wish to change (from list_wishes)"`
	Name       *string  `json:"name,omitempty" jsonschema:"a new name; leave it out to keep the current one"`
	Note       *string  `json:"note,omitempty" jsonschema:"a new note; an empty string removes the note"`
	URL        *string  `json:"url,omitempty" jsonschema:"a new http or https link; an empty string removes the link"`
	Price      *float64 `json:"price,omitempty" jsonschema:"a new price, zero or more"`
	ClearPrice bool     `json:"clear_price,omitempty" jsonschema:"true removes the price; can't be combined with price"`
	Quantity   *int     `json:"quantity,omitempty" jsonschema:"a new number of this the owner wants, from 1 to 99"`
}

type deleteWishArgs struct {
	WishID string `json:"wish_id" jsonschema:"the ID of the wish to delete (from list_wishes)"`
}

type endWishClaimsArgs struct {
	WishID string `json:"wish_id" jsonschema:"the ID of the wish (from list_wishes)"`
}

type gotWishArgs struct {
	WishID   string `json:"wish_id" jsonschema:"the ID of the wish (from list_wishes)"`
	Quantity *int   `json:"quantity,omitempty" jsonschema:"how many were received, for a wish that several are wanted of; the rest stay on the wishlist. Left out, all of them were"`
}

type receivedWishOut struct {
	ID       string `json:"id"`
	Received bool   `json:"received"`
}

type deletedWishOut struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
}

// errWishlistNotAccessible is the one answer for a wishlist that doesn't exist
// and one the caller may not change, so a tool call can't be used to find out
// which wishlist IDs exist.
var errWishlistNotAccessible = errors.New("wishlist not found or not accessible")

// errWishNotAccessible does the same for wishes.
var errWishNotAccessible = errors.New("wish not found or not accessible")

// wishDeletedNotifier tells the claimers of a wish delete_wish removed; tests
// replace it.
var wishDeletedNotifier = controllers.NotifyWishDeleted

// quantityLoweredNotifier tells the claimers of a wish whose quantity
// update_wish lowered; tests replace it.
var quantityLoweredNotifier = controllers.NotifyWishQuantityLowered

func registerWriteTools(server *mcp.Server) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "add_wish",
		Description: "Add a wish to a wishlist you own or collaborate on. Provide the wishlist_id (from list_wishlists) and a name of at least five characters; note, url, price and quantity are optional. Returns the new wish.",
	}, addWish)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "update_wish",
		Description: "Change a wish's name, note, link, price or quantity. Provide the wish_id (from list_wishes) and only the fields to change: an empty note or url removes it, and clear_price removes the price. A wish can be on several of your wishlists, and the change shows on all of them. Returns the updated wish.",
	}, updateWish)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "got_wish",
		Description: "Mark a wish as received, for something the user says they got. Provide the wish_id (from list_wishes). It leaves every wishlist it is on for the user's Received gifts page in the web app, where they can put it back. When several are wanted and only some were received, give the quantity, and the rest stay wanted. This works the same whether or not anyone had claimed the wish, and never says which.",
	}, gotWish)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "still_want_wish",
		Description: "Make a wish claimable again once an occasion is over, for something the user didn't get or wants again. Provide the wish_id (from list_wishes). The wish stays on its wishlists. Anyone who had claimed it loses their claim, which can't be undone and may make two people buy it. So only use it when the user asks for exactly this, and before the occasion has been, or when the wishlist has no date, warn them and get a clear yes first. Never use it only to confirm that a wish is still wanted: it already is. This works the same whether or not anyone had claimed the wish, and never says which. Returns the wish.",
	}, stillWantWish)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "delete_wish",
		Description: "Delete a wish. Provide the wish_id (from list_wishes). A wish can be on several of your wishlists, and this deletes it from all of them. If someone had claimed it, they are told by e-mail when the server has e-mail set up.",
	}, deleteWish)
}

func addWish(ctx context.Context, _ *mcp.CallToolRequest, args addWishArgs) (*mcp.CallToolResult, any, error) {
	userID, err := requireScope(ctx, scopeWishlistsWrite)
	if err != nil {
		return nil, nil, err
	}

	wishlistID, err := utilities.ParseID(strings.TrimSpace(args.WishlistID))
	if err != nil {
		return nil, nil, errors.New("invalid wishlist_id")
	}

	if err := requireWishlistEditor(userID, wishlistID); err != nil {
		return nil, nil, err
	}

	name := strings.TrimSpace(args.Name)
	note := strings.TrimSpace(args.Note)
	wishURL := strings.TrimSpace(args.URL)
	if err := validateWishName(name); err != nil {
		return nil, nil, err
	}
	if err := validateWishText("note", note); err != nil {
		return nil, nil, err
	}
	if err := validateWishURL(wishURL); err != nil {
		return nil, nil, err
	}
	if err := validateWishPrice(args.Price); err != nil {
		return nil, nil, err
	}
	quantity := 1
	if args.Quantity != nil {
		if err := validateWishQuantity(*args.Quantity); err != nil {
			return nil, nil, err
		}
		quantity = *args.Quantity
	}

	unique, err := database.VerifyUniqueWishNameInWishlistIgnoringCase(name, wishlistID, uuid.Nil)
	if err != nil {
		logger.Log.Error("Failed to verify unique wish name. Error: " + err.Error())
		return nil, nil, errors.New("failed to check the wish name")
	} else if !unique {
		return nil, nil, errors.New("there is already a wish with that name on this wishlist")
	}

	wish := models.Wish{
		OwnerID:    userID,
		WishlistID: wishlistID,
		Name:       name,
		Note:       note,
		URL:        wishURL,
		Price:      args.Price,
		Quantity:   quantity,
	}
	wish.ID = uuid.New()

	created, err := database.CreateWishInDB(wish)
	if err != nil {
		logger.Log.Error("Failed to create wish. Error: " + err.Error())
		return nil, nil, errors.New("failed to save the wish")
	}
	return jsonResult(newWishOut(created)), nil, nil
}

func updateWish(ctx context.Context, _ *mcp.CallToolRequest, args updateWishArgs) (*mcp.CallToolResult, any, error) {
	userID, err := requireScope(ctx, scopeWishlistsWrite)
	if err != nil {
		return nil, nil, err
	}

	wishID, err := utilities.ParseID(strings.TrimSpace(args.WishID))
	if err != nil {
		return nil, nil, errors.New("invalid wish_id")
	}

	if args.ClearPrice && args.Price != nil {
		return nil, nil, errors.New("give either price or clear_price, not both")
	}
	if err := validateWishPrice(args.Price); err != nil {
		return nil, nil, err
	}
	if args.Quantity != nil {
		if err := validateWishQuantity(*args.Quantity); err != nil {
			return nil, nil, err
		}
	}

	wish, wishlists, err := loadEditableWish(userID, wishID)
	if err != nil {
		return nil, nil, err
	}

	if args.Name != nil {
		name := strings.TrimSpace(*args.Name)
		if name != wish.Name {
			if err := validateWishName(name); err != nil {
				return nil, nil, err
			}
			// The name shows on every list the wish is on.
			for _, wishlist := range wishlists {
				unique, err := database.VerifyUniqueWishNameInWishlistIgnoringCase(name, wishlist.ID, wish.ID)
				if err != nil {
					logger.Log.Error("Failed to verify unique wish name. Error: " + err.Error())
					return nil, nil, errors.New("failed to check the wish name")
				} else if !unique {
					return nil, nil, errors.New("there is already a wish with that name on one of the wish's wishlists")
				}
			}
			wish.Name = name
		}
	}

	if args.Note != nil {
		note := strings.TrimSpace(*args.Note)
		if err := validateWishText("note", note); err != nil {
			return nil, nil, err
		}
		wish.Note = note
	}

	if args.URL != nil {
		wishURL := strings.TrimSpace(*args.URL)
		if err := validateWishURL(wishURL); err != nil {
			return nil, nil, err
		}
		wish.URL = wishURL
	}

	if args.ClearPrice {
		wish.Price = nil
	} else if args.Price != nil {
		wish.Price = args.Price
	}

	// As in the web app, a quantity below what is claimed is accepted, and
	// the claimers are told rather than the caller.
	previousQuantity := wish.Quantity
	save := database.UpdateWishInDB
	changesQuantity := args.Quantity != nil && *args.Quantity != wish.Quantity
	if changesQuantity {
		wish.Quantity = *args.Quantity
		save = database.UpdateWishAndQuantityInDB
	}

	updated, err := save(*wish)
	if err != nil {
		logger.Log.Error("Failed to update wish. Error: " + err.Error())
		return nil, nil, errors.New("failed to save the wish")
	}
	if changesQuantity && updated.Quantity < previousQuantity {
		quantityLoweredNotifier(updated)
	}
	return jsonResult(newWishOut(updated)), nil, nil
}

// gotWish marks a wish as received; see controllers.EndWishClaims.
func gotWish(ctx context.Context, _ *mcp.CallToolRequest, args gotWishArgs) (*mcp.CallToolResult, any, error) {
	quantity := 0
	if args.Quantity != nil {
		if *args.Quantity < 1 {
			return nil, nil, errReceivedQuantity
		}
		quantity = *args.Quantity
	}
	wish, err := endWishClaims(ctx, args.WishID, true, quantity)
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(receivedWishOut{ID: wish.ID.String(), Received: true}), nil, nil
}

// stillWantWish makes a wish claimable again; see controllers.EndWishClaims.
func stillWantWish(ctx context.Context, _ *mcp.CallToolRequest, args endWishClaimsArgs) (*mcp.CallToolResult, any, error) {
	wish, err := endWishClaims(ctx, args.WishID, false, 0)
	if err != nil {
		return nil, nil, err
	}
	return jsonResult(newWishOut(*wish)), nil, nil
}

// errReceivedQuantity refuses to mark that many of a wish as received.
var errReceivedQuantity = errors.New("quantity must be at least 1 and no more than are wanted")

func endWishClaims(ctx context.Context, id string, got bool, quantity int) (*models.Wish, error) {
	userID, err := requireScope(ctx, scopeWishlistsWrite)
	if err != nil {
		return nil, err
	}
	wishID, err := utilities.ParseID(strings.TrimSpace(id))
	if err != nil {
		return nil, errors.New("invalid wish_id")
	}
	wish, _, err := loadEditableWish(userID, wishID)
	if err != nil {
		return nil, err
	}

	if got {
		err = controllers.EndWishClaims(map[uuid.UUID]int{wish.ID: quantity}, nil)
	} else {
		err = controllers.EndWishClaims(nil, []uuid.UUID{wish.ID})
	}
	if errors.Is(err, database.ErrWishNotFound) {
		return nil, errWishNotAccessible
	} else if errors.Is(err, database.ErrReceivedQuantity) {
		return nil, errReceivedQuantity
	} else if err != nil {
		logger.Log.Error("Failed to end the claims of a wish. Error: " + err.Error())
		return nil, errors.New("failed to update the wish")
	}
	return wish, nil
}

func deleteWish(ctx context.Context, _ *mcp.CallToolRequest, args deleteWishArgs) (*mcp.CallToolResult, any, error) {
	userID, err := requireScope(ctx, scopeWishlistsWrite)
	if err != nil {
		return nil, nil, err
	}

	wishID, err := utilities.ParseID(strings.TrimSpace(args.WishID))
	if err != nil {
		return nil, nil, errors.New("invalid wish_id")
	}

	wish, wishlists, err := loadEditableWish(userID, wishID)
	if err != nil {
		return nil, nil, err
	}

	if err := controllers.DeleteWishEverywhere(wish); err != nil {
		logger.Log.Error("Failed to delete wish. Error: " + err.Error())
		return nil, nil, errors.New("failed to delete the wish")
	}
	wishDeletedNotifier(*wish, wishlists, nil)

	return jsonResult(deletedWishOut{ID: wish.ID.String(), Deleted: true}), nil, nil
}

// requireWishlistEditor checks that the user may change the wishes on a
// wishlist: its owner or one of its collaborators, as in the web app. Both
// checks only match a wishlist that hasn't been deleted.
func requireWishlistEditor(userID uuid.UUID, wishlistID uuid.UUID) error {
	owns, err := database.VerifyUserOwnershipToWishlist(userID, wishlistID)
	if err != nil {
		logger.Log.Error("Failed to verify ownership of wishlist. Error: " + err.Error())
		return errors.New("failed to check access to the wishlist")
	} else if owns {
		return nil
	}

	collaborates, err := database.VerifyWishlistCollaboratorToWishlist(wishlistID, userID)
	if err != nil {
		logger.Log.Error("Failed to verify wishlist collaborator status. Error: " + err.Error())
		return errors.New("failed to check access to the wishlist")
	} else if !collaborates {
		return errWishlistNotAccessible
	}
	return nil
}

// errWishOnOtherWishlists refuses a change to a wish the user may change on
// some of its wishlists but not all: what update_wish and delete_wish change
// shows on all of them.
var errWishOnOtherWishlists = errors.New("this wish is also on wishlists you can't change, so you can't change or delete it")

// loadEditableWish returns an enabled wish the user may change on every
// wishlist it is on, with those wishlists. A wish that doesn't exist, was
// deleted, or is only on wishlists the user can't change all get the same
// error.
func loadEditableWish(userID uuid.UUID, wishID uuid.UUID) (*models.Wish, []models.Wishlist, error) {
	wish, err := database.GetWishByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get wish. Error: " + err.Error())
		return nil, nil, errors.New("failed to load the wish")
	} else if wish == nil {
		return nil, nil, errWishNotAccessible
	}

	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		logger.Log.Error("Failed to get the wishlists of the wish. Error: " + err.Error())
		return nil, nil, errors.New("failed to load the wish")
	} else if len(wishlists) == 0 {
		return nil, nil, errWishNotAccessible
	}

	editsAny, editsAll := false, true
	for _, wishlist := range wishlists {
		if err := requireWishlistEditor(userID, wishlist.ID); errors.Is(err, errWishlistNotAccessible) {
			editsAll = false
		} else if err != nil {
			return nil, nil, err
		} else {
			editsAny = true
		}
	}
	if !editsAny {
		return nil, nil, errWishNotAccessible
	} else if !editsAll {
		return nil, nil, errWishOnOtherWishlists
	}
	return wish, wishlists, nil
}

func validateWishName(name string) error {
	if utf8.RuneCountInString(name) < 5 {
		return errors.New("the name of the wish must be five or more characters")
	}
	return validateWishText("name", name)
}

// validateWishText applies the check the web app's `text` sanitize tag does:
// wish text is shown to other users, so it may not carry markup characters.
func validateWishText(field string, value string) error {
	if valid, requirements := utilities.ValidateTextCharacters(value); !valid {
		return fmt.Errorf("invalid %s: %s", field, requirements)
	}
	return nil
}

func validateWishPrice(price *float64) error {
	if price != nil && *price < 0 {
		return errors.New("invalid price: it can't be negative")
	}
	return nil
}

func validateWishQuantity(quantity int) error {
	if !controllers.ValidWishQuantity(quantity) {
		return fmt.Errorf("invalid quantity: it must be a whole number from 1 to %d", controllers.MaxWishQuantity)
	}
	return nil
}

func validateWishURL(wishURL string) error {
	if wishURL == "" {
		return nil
	}
	if err := validateWishText("url", wishURL); err != nil {
		return err
	}
	if !controllers.IsValidWishURL(wishURL) {
		return errors.New("invalid url: it must be an absolute http or https link")
	}
	return nil
}
