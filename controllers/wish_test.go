package controllers

import (
	"aunefyren/poenskelisten/config"
	"aunefyren/poenskelisten/database"
	"aunefyren/poenskelisten/models"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// wishCtx builds a gin test context for a request with an optional JSON body.
func wishCtx(method, path, body string) (*httptest.ResponseRecorder, *gin.Context) {
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	ctx.Request = httptest.NewRequest(method, path, reader)
	ctx.Request.Header.Set("Content-Type", "application/json")
	return w, ctx
}

// makeClaimable flips a wishlist's Claimable flag on and persists it.
func makeClaimable(t *testing.T, wishlist models.Wishlist) models.Wishlist {
	t.Helper()
	wishlist.Claimable = boolPtr(true)
	updated, err := database.UpdateWishlistInDB(wishlist)
	if err != nil {
		t.Fatalf("failed to make wishlist claimable: %v", err)
	}
	return updated
}

// addWishCollaborator adds userID as a collaborator on wishlistID.
func addWishCollaborator(t *testing.T, wishlistID, userID uuid.UUID) {
	t.Helper()
	collab := models.WishlistCollaborator{
		UserID:     userID,
		WishlistID: wishlistID,
		Enabled:    true,
	}
	collab.ID = uuid.New()
	if err := database.CreateWishlistCollaboratorInDB(collab); err != nil {
		t.Fatalf("failed to add wishlist collaborator: %v", err)
	}
}

func parseWishBody(t *testing.T, w *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	var body map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse response body: %v; raw=%s", err, w.Body.String())
	}
	return body
}

// --- GetWishesFromWishlist ---

func TestGetWishesFromWishlist_Success(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("GET", "/api/wishes?wishlist="+wishlist.ID.String(), "")
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	GetWishesFromWishlist(ctx)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	body := parseWishBody(t, w)
	wishes, ok := body["wishes"].([]interface{})
	if !ok || len(wishes) != 1 {
		t.Errorf("wishes = %v, want 1 entry", body["wishes"])
	}
}

func TestGetWishesFromWishlist_GroupMemberSuccess(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	member := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, member.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("GET", "/api/wishes?wishlist="+wishlist.ID.String(), "")
	ctx.Request.Header.Set("Authorization", authHeader(t, member.ID, false))
	GetWishesFromWishlist(ctx)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
}

func TestGetWishesFromWishlist_MissingQuery(t *testing.T) {
	setupControllersDB(t)
	w, ctx := wishCtx("GET", "/api/wishes", "")
	GetWishesFromWishlist(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 without a wishlist query param", w.Code)
	}
}

func TestGetWishesFromWishlist_MissingAuth(t *testing.T) {
	setupControllersDB(t)
	w, ctx := wishCtx("GET", "/api/wishes?wishlist="+uuid.NewString(), "")
	GetWishesFromWishlist(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 without auth", w.Code)
	}
}

func TestGetWishesFromWishlist_InvalidWishlistID(t *testing.T) {
	setupControllersDB(t)
	user := createTestUser(t)
	w, ctx := wishCtx("GET", "/api/wishes?wishlist=not-a-uuid", "")
	ctx.Request.Header.Set("Authorization", authHeader(t, user.ID, false))
	GetWishesFromWishlist(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed wishlist id", w.Code)
	}
}

func TestGetWishesFromWishlist_NotMember(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	stranger := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	w, ctx := wishCtx("GET", "/api/wishes?wishlist="+wishlist.ID.String(), "")
	ctx.Request.Header.Set("Authorization", authHeader(t, stranger.ID, false))
	GetWishesFromWishlist(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a non-member", w.Code)
	}
}

func TestGetWishesFromWishlist_WishesQueryFailure(t *testing.T) {
	// Migrate without the Wish table so database.GetWishesFromWishlist fails
	// after ownership verification succeeds.
	setupControllersDB(t, &models.User{}, &models.Wishlist{}, &models.WishlistMembership{}, &models.GroupMembership{}, &models.Group{})
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	w, ctx := wishCtx("GET", "/api/wishes?wishlist="+wishlist.ID.String(), "")
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	GetWishesFromWishlist(ctx)
	if w.Code != 500 {
		t.Fatalf("status = %d, want 500 when the wish table is unavailable; body=%s", w.Code, w.Body.String())
	}
}

func TestGetWishesFromWishlist_CollaboratorsQueryFailure(t *testing.T) {
	// Migrate without the WishlistCollaborator table so
	// database.GetWishlistCollaboratorsFromWishlist fails at the last step.
	setupControllersDB(t, &models.User{}, &models.Wishlist{}, &models.WishlistMembership{}, &models.GroupMembership{}, &models.Group{}, &models.Wish{})
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("GET", "/api/wishes?wishlist="+wishlist.ID.String(), "")
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	GetWishesFromWishlist(ctx)
	if w.Code != 500 {
		t.Fatalf("status = %d, want 500 when the wishlist_collaborators table is unavailable; body=%s", w.Code, w.Body.String())
	}
}

// --- RegisterWish ---

func TestRegisterWish_Success(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), `{"name":"A nice gift","note":"","url":""}`)
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	RegisterWish(ctx)

	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
}

func TestRegisterWish_CollaboratorSuccess(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)

	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), `{"name":"Collab gift"}`)
	ctx.Request.Header.Set("Authorization", authHeader(t, collaborator.ID, false))
	RegisterWish(ctx)

	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
}

func TestRegisterWish_MissingWishlistQuery(t *testing.T) {
	setupControllersDB(t)
	w, ctx := wishCtx("POST", "/api/wishes", `{"name":"A nice gift"}`)
	RegisterWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 without a wishlist query param", w.Code)
	}
}

func TestRegisterWish_BadJSON(t *testing.T) {
	setupControllersDB(t)
	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+uuid.NewString(), `{not-json`)
	RegisterWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for malformed JSON", w.Code)
	}
}

func TestRegisterWish_InvalidWishlistID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	w, ctx := wishCtx("POST", "/api/wishes?wishlist=not-a-uuid", `{"name":"A nice gift"}`)
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	RegisterWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed wishlist id", w.Code)
	}
}

func TestRegisterWish_NotOwnerOrCollaborator(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	stranger := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), `{"name":"A nice gift"}`)
	ctx.Request.Header.Set("Authorization", authHeader(t, stranger.ID, false))
	RegisterWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a non-owner/collaborator", w.Code)
	}
}

func TestRegisterWish_NameTooShort(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), `{"name":"Hi"}`)
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	RegisterWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a too-short name", w.Code)
	}
}

func TestRegisterWish_DuplicateName(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	existing := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), `{"name":"`+existing.Name+`"}`)
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	RegisterWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a duplicate name; body=%s", w.Code, w.Body.String())
	}
}

// rejectedWishURLs are wish links the API must refuse: script-bearing schemes
// (GHSA-vcq4-qpww-7pc5 — the frontend hands the stored value to window.open),
// values that would resolve against the app's own origin, and malformed URLs.
var rejectedWishURLs = []string{
	"http://",
	"javascript:alert(1)",
	"JavaScript://x/%0aalert(1)",
	"data:text/html,<script>alert(1)</script>",
	"vbscript:msgbox(1)",
	"example.com/path",
	"//example.com/path",
	"/relative/path",
	"ftp://example.com/file",
	"https://exa mple.com",
	"https://example.com/\nalert(1)",
}

func wishURLBody(t *testing.T, name, rawURL string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"name": name, "url": rawURL})
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	return string(body)
}

func TestRegisterWish_InvalidURL(t *testing.T) {
	for _, rawURL := range rejectedWishURLs {
		t.Run(rawURL, func(t *testing.T) {
			setupControllersDB(t)
			owner := createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)

			w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), wishURLBody(t, "A nice gift", rawURL))
			ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
			RegisterWish(ctx)
			if w.Code != 400 {
				t.Fatalf("status = %d, want 400 for URL %q; body=%s", w.Code, rawURL, w.Body.String())
			}
		})
	}
}

// The advisory's proof-of-concept URL is a well-formed http URL; it is stored
// as-is and made harmless by the frontend never splicing it into inline script.
func TestRegisterWish_URLWithQuotesIsStoredVerbatim(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	rawURL := "http://localhost:8080/');alert('XSS_TEST');//"

	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), wishURLBody(t, "A nice gift", rawURL))
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	RegisterWish(ctx)
	if w.Code != 201 && w.Code != 200 {
		t.Fatalf("status = %d, want success; body=%s", w.Code, w.Body.String())
	}
}

func TestRegisterWish_CollaboratorCheckDBFailure(t *testing.T) {
	// Migrate without the WishlistCollaborator table so
	// database.VerifyWishlistCollaboratorToWishlist fails immediately.
	setupControllersDB(t, &models.User{}, &models.Wishlist{})
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), `{"name":"A nice gift"}`)
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	RegisterWish(ctx)
	if w.Code != 500 {
		t.Fatalf("status = %d, want 500 when the wishlist_collaborators table is unavailable; body=%s", w.Code, w.Body.String())
	}
}

func TestRegisterWish_UniqueNameCheckDBFailure(t *testing.T) {
	// Migrate without the Wish table so database.VerifyUniqueWishNameInWishlist
	// fails after every earlier check/validation has passed.
	setupControllersDB(t, &models.User{}, &models.Wishlist{}, &models.WishlistCollaborator{})
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), `{"name":"A nice gift"}`)
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	RegisterWish(ctx)
	if w.Code != 500 {
		t.Fatalf("status = %d, want 500 when the wish table is unavailable; body=%s", w.Code, w.Body.String())
	}
}

func TestRegisterWish_InvalidImageData(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), `{"name":"A nice gift","image_data":"not-valid-base64-image-data"}`)
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	RegisterWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for invalid image data; body=%s", w.Code, w.Body.String())
	}
	if found, _, err := database.GetWishesFromWishlist(wishlist.ID); err != nil || found {
		t.Errorf("a wish was created despite its image being refused (found=%v, err=%v)", found, err)
	}
}

// An image over the pixel limit is refused before the wish is created, so the
// wishlist doesn't end up with a wish missing its image.
func TestRegisterWish_OversizedImageCreatesNothing(t *testing.T) {
	setupControllersDB(t)
	wishTestImageDir(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	body := `{"name":"A nice gift","image_data":"` + imageTestDataURI("image/png", imageTestPNGHeader(6000, 4001)) + `"}`
	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), body)
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	RegisterWish(ctx)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "megapixels") {
		t.Fatalf("status = %d, want 400 naming the pixel limit; body=%s", w.Code, w.Body.String())
	}
	if found, _, err := database.GetWishesFromWishlist(wishlist.ID); err != nil || found {
		t.Errorf("a wish was created despite its image being refused (found=%v, err=%v)", found, err)
	}
}

// A refused image leaves the wish as it was, without creating the category
// named in the same request.
func TestAPIUpdateWish_OversizedImageChangesNothing(t *testing.T) {
	setupControllersDB(t)
	wishTestImageDir(t)
	req := wishTestUpdateFixture(`{"name":"Renamed %s","category_name":"Books","image_data":"` + imageTestDataURI("image/png", imageTestPNGHeader(6000, 4001)) + `"}`)(t)
	wishID := uuid.MustParse(req.params.ByName("wish_id"))
	before, err := database.GetWishByWishID(wishID)
	if err != nil {
		t.Fatal(err)
	}

	w := wishTestSend(t, req, authHeader(t, req.userID, false))
	if w.Code != 400 || !strings.Contains(w.Body.String(), "megapixels") {
		t.Fatalf("status = %d, want 400 naming the pixel limit; body=%s", w.Code, w.Body.String())
	}
	after, err := database.GetWishByWishID(wishID)
	if err != nil || after.Name != before.Name {
		t.Errorf("wish name = %q (err %v), want it unchanged as %q", after.Name, err, before.Name)
	}
	categories, err := database.GetWishCategoriesFromWishlist(before.WishlistID)
	if err != nil || len(categories) != 0 {
		t.Errorf("categories = %v (err %v), want none created", categories, err)
	}
	if exists, err := CheckIfWishImageExists(wishID); err != nil || exists {
		t.Errorf("image stored = %v (err %v), want none", exists, err)
	}
}

// --- DeleteWish ---

func TestDeleteWish_Success(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("DELETE", "/api/wishes/"+wish.ID.String(), "")
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	DeleteWish(ctx)

	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
}

func TestDeleteWish_InvalidID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	w, ctx := wishCtx("DELETE", "/api/wishes/not-a-uuid", "")
	ctx.Params = gin.Params{{Key: "wish_id", Value: "not-a-uuid"}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	DeleteWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed wish id", w.Code)
	}
}

func TestDeleteWish_NotOwner(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	stranger := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("DELETE", "/api/wishes/"+wish.ID.String(), "")
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, stranger.ID, false))
	DeleteWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a non-owner/collaborator", w.Code)
	}
}

// --- RegisterWishClaim / RemoveWishClaim ---

// claimSetup builds a claimable wishlist owned by owner, containing one wish
// (also owned by owner), with claimant made a member via a group.
func claimSetup(t *testing.T) (owner, claimant models.User, wishlist models.Wishlist, wish models.Wish) {
	t.Helper()
	owner = createTestUser(t)
	claimant = createTestUser(t)
	wishlist = createTestWishlist(t, owner.ID)
	wishlist = makeClaimable(t, wishlist)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, claimant.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	wish = createTestWish(t, owner.ID, wishlist.ID)
	return
}

func TestRegisterWishClaim_Success(t *testing.T) {
	setupControllersDB(t)
	_, claimant, _, wish := claimSetup(t)

	w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/claim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, claimant.ID, false))
	RegisterWishClaim(ctx)

	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
}

func TestRegisterWishClaim_SuccessWithWishlistID(t *testing.T) {
	setupControllersDB(t)
	_, claimant, wishlist, wish := claimSetup(t)

	w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/claim", `{"wishlist_id":"`+wishlist.ID.String()+`"}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, claimant.ID, false))
	RegisterWishClaim(ctx)

	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
	body := parseWishBody(t, w)
	if _, ok := body["wishes"]; !ok {
		t.Error("expected the wishes list to be returned when wishlist_id is given")
	}
}

func TestRegisterWishClaim_BadJSON(t *testing.T) {
	setupControllersDB(t)
	w, ctx := wishCtx("POST", "/api/wishes/"+uuid.NewString()+"/claim", `{not-json`)
	RegisterWishClaim(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for malformed JSON", w.Code)
	}
}

func TestRegisterWishClaim_InvalidWishID(t *testing.T) {
	setupControllersDB(t)
	claimant := createTestUser(t)
	w, ctx := wishCtx("POST", "/api/wishes/not-a-uuid/claim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: "not-a-uuid"}}
	ctx.Request.Header.Set("Authorization", authHeader(t, claimant.ID, false))
	RegisterWishClaim(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed wish id", w.Code)
	}
}

func TestRegisterWishClaim_NotClaimable(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	claimant := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID) // Claimable defaults to false
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, claimant.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/claim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, claimant.ID, false))
	RegisterWishClaim(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a non-claimable wishlist", w.Code)
	}
}

func TestRegisterWishClaim_NotMember(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	stranger := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wishlist = makeClaimable(t, wishlist)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/claim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, stranger.ID, false))
	RegisterWishClaim(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a non-member", w.Code)
	}
}

func TestRegisterWishClaim_CollaboratorForbidden(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wishlist = makeClaimable(t, wishlist)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, collaborator.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/claim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, collaborator.ID, false))
	RegisterWishClaim(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a collaborator trying to claim", w.Code)
	}
}

func TestRegisterWishClaim_OwnWish(t *testing.T) {
	setupControllersDB(t)
	owner, _, _, wish := claimSetup(t)

	w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/claim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	RegisterWishClaim(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 when claiming your own wish", w.Code)
	}
}

// removeWishCollaborator takes userID off wishlistID's collaborators, as the
// list's owner does from the wishlist page.
func removeWishCollaborator(t *testing.T, wishlistID, userID uuid.UUID) {
	t.Helper()
	collab, err := database.GetWishlistCollaboratorByUserIDAndWishlistID(wishlistID, userID)
	if err != nil {
		t.Fatalf("failed to find wishlist collaborator: %v", err)
	}
	if err := database.DeleteWishlistCollaboratorByWishlistCollaboratorID(collab.ID); err != nil {
		t.Fatalf("failed to remove wishlist collaborator: %v", err)
	}
}

// A collaborator can't claim a wish they added to the list, but once removed
// from it they claim it like any other member: having added it doesn't count.
func TestRegisterWishClaim_RemovedCollaboratorClaimsWishTheyAdded(t *testing.T) {
	setupControllersDB(t)
	_, member, wishlist, _ := claimSetup(t)
	addWishCollaborator(t, wishlist.ID, member.ID)
	wish := createTestWish(t, member.ID, wishlist.ID)

	claim := func() *httptest.ResponseRecorder {
		w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/claim", `{}`)
		ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
		ctx.Request.Header.Set("Authorization", authHeader(t, member.ID, false))
		RegisterWishClaim(ctx)
		return w
	}

	if w := claim(); w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a collaborator; body=%s", w.Code, w.Body.String())
	}

	removeWishCollaborator(t, wishlist.ID, member.ID)
	if w := claim(); w.Code != 201 {
		t.Fatalf("status = %d, want 201 once no longer a collaborator; body=%s", w.Code, w.Body.String())
	}
	if !isOnClaim(t, wish.ID, member.ID) {
		t.Error("the removed collaborator's claim wasn't stored")
	}
}

// Once removed, a collaborator sees the claims of a wish they added and may
// claim it; while still a collaborator they see neither.
func TestConvertWishToWishObject_RemovedCollaboratorSeesClaimsOfWishTheyAdded(t *testing.T) {
	setupControllersDB(t)
	_, member, wishlist, _ := claimSetup(t)
	other := createTestUser(t)
	addWishCollaborator(t, wishlist.ID, member.ID)
	wish := createTestWish(t, member.ID, wishlist.ID)
	wishTestSeedClaim(t, wish.ID, other.ID)

	wishObject, err := ConvertWishToWishObject(wish, &member.ID)
	if err != nil {
		t.Fatalf("ConvertWishToWishObject: %v", err)
	}
	if len(wishObject.WishClaim) != 0 || wishObject.ClaimedQuantity != 0 {
		t.Errorf("a collaborator saw the claims: %+v", wishObject.WishClaim)
	}

	removeWishCollaborator(t, wishlist.ID, member.ID)
	wishObject, err = ConvertWishToWishObject(wish, &member.ID)
	if err != nil {
		t.Fatalf("ConvertWishToWishObject: %v", err)
	}
	if len(wishObject.WishClaim) != 1 || wishObject.ClaimedQuantity != 1 {
		t.Errorf("claims = %+v (claimed %d), want the one claim", wishObject.WishClaim, wishObject.ClaimedQuantity)
	}
	if !wishObject.WishClaimable {
		t.Error("the wish isn't claimable for the removed collaborator")
	}
}

func TestRegisterWishClaim_AlreadyClaimed(t *testing.T) {
	setupControllersDB(t)
	owner, claimant, wishlist, wish := claimSetup(t)

	secondClaimant := createTestUser(t)
	group2 := createTestGroup(t, owner.ID)
	addGroupMembership(t, group2.ID, secondClaimant.ID)
	addWishlistMembership(t, wishlist.ID, group2.ID)

	claim := models.WishClaim{UserID: claimant.ID, WishID: wish.ID, Enabled: true}
	claim.ID = uuid.New()
	if _, err := database.CreateWishClaimInDB(claim, nil); err != nil {
		t.Fatalf("failed to seed claim: %v", err)
	}

	w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/claim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, secondClaimant.ID, false))
	RegisterWishClaim(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for an already-claimed wish", w.Code)
	}
}

func TestRemoveWishClaim_Success(t *testing.T) {
	setupControllersDB(t)
	_, claimant, _, wish := claimSetup(t)

	claim := models.WishClaim{UserID: claimant.ID, WishID: wish.ID, Enabled: true}
	claim.ID = uuid.New()
	if _, err := database.CreateWishClaimInDB(claim, nil); err != nil {
		t.Fatalf("failed to seed claim: %v", err)
	}

	w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/unclaim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, claimant.ID, false))
	RemoveWishClaim(ctx)
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
}

func TestRemoveWishClaim_NotClaimed(t *testing.T) {
	setupControllersDB(t)
	_, claimant, _, wish := claimSetup(t)

	w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/unclaim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, claimant.ID, false))
	RemoveWishClaim(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 when nothing was claimed", w.Code)
	}
}

// A collaborator who isn't on a claim has nothing to leave.
func TestRemoveWishClaim_CollaboratorForbidden(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wishlist = makeClaimable(t, wishlist)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, collaborator.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/unclaim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, collaborator.ID, false))
	RemoveWishClaim(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a collaborator trying to unclaim", w.Code)
	}
}

// Someone who came to manage one of the wish's lists after claiming it can
// still take themselves off the claim, though they may no longer claim it.
func TestRemoveWishClaim_CollaboratorOnAClaimCanLeave(t *testing.T) {
	setupControllersDB(t)
	_, claimant, wishlist, wish := claimSetup(t)
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	addWishCollaborator(t, wishlist.ID, claimant.ID)

	w := wishTestSend(t, wishTestReq{handler: RemoveWishClaim, method: "POST", body: `{"wishlist_id":"` + wishlist.ID.String() + `"}`, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, claimant.ID, false))
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	if claims, _ := database.GetWishClaimFromWish(wish.ID); len(claims) != 0 {
		t.Errorf("claims = %v, want none", claims)
	}
}

func TestRemoveWishClaim_BadJSON(t *testing.T) {
	setupControllersDB(t)
	w, ctx := wishCtx("POST", "/api/wishes/"+uuid.NewString()+"/unclaim", `{not-json`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: uuid.NewString()}}
	RemoveWishClaim(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for malformed JSON", w.Code)
	}
}

func TestRemoveWishClaim_MissingAuth(t *testing.T) {
	setupControllersDB(t)
	w, ctx := wishCtx("POST", "/api/wishes/"+uuid.NewString()+"/unclaim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: uuid.NewString()}}
	RemoveWishClaim(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 without auth", w.Code)
	}
}

func TestRemoveWishClaim_InvalidWishID(t *testing.T) {
	setupControllersDB(t)
	user := createTestUser(t)
	w, ctx := wishCtx("POST", "/api/wishes/not-a-uuid/unclaim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: "not-a-uuid"}}
	ctx.Request.Header.Set("Authorization", authHeader(t, user.ID, false))
	RemoveWishClaim(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed wish id", w.Code)
	}
}

func TestRemoveWishClaim_ClaimTableMissing(t *testing.T) {
	// Migrate without the WishClaim table so database.LeaveWishClaim fails,
	// after every earlier ownership/membership check has passed.
	setupControllersDB(t, &models.User{}, &models.Wishlist{}, &models.WishlistMembership{}, &models.WishlistCollaborator{}, &models.Group{}, &models.GroupMembership{}, &models.Wish{})
	owner := createTestUser(t)
	claimant := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wishlist = makeClaimable(t, wishlist)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, claimant.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/unclaim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, claimant.ID, false))
	RemoveWishClaim(ctx)
	if w.Code != 500 {
		t.Fatalf("status = %d, want 500 when the wish_claims table is unavailable; body=%s", w.Code, w.Body.String())
	}
}

// --- APIUpdateWish ---

func TestAPIUpdateWish_Success(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("PUT", "/api/wishes/"+wish.ID.String(), `{"name":"Updated name","note":"updated note"}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	APIUpdateWish(ctx)

	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
}

func TestAPIUpdateWish_CollaboratorCheckDBFailure(t *testing.T) {
	// Migrate without the WishlistCollaborator table so
	// database.VerifyWishlistCollaboratorToWishlist fails, after the wish
	// lookup has already succeeded.
	setupControllersDB(t, &models.User{}, &models.Wishlist{}, &models.Wish{})
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("PUT", "/api/wishes/"+wish.ID.String(), `{"name":"Updated name"}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	APIUpdateWish(ctx)
	if w.Code != 500 {
		t.Fatalf("status = %d, want 500 when the wishlist_collaborators table is unavailable; body=%s", w.Code, w.Body.String())
	}
}

func TestAPIUpdateWish_BadJSON(t *testing.T) {
	setupControllersDB(t)
	w, ctx := wishCtx("PUT", "/api/wishes/"+uuid.NewString(), `{not-json`)
	APIUpdateWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for malformed JSON", w.Code)
	}
}

func TestAPIUpdateWish_InvalidID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	w, ctx := wishCtx("PUT", "/api/wishes/not-a-uuid", `{"name":"Updated name"}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: "not-a-uuid"}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	APIUpdateWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed wish id", w.Code)
	}
}

func TestAPIUpdateWish_NotFound(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	w, ctx := wishCtx("PUT", "/api/wishes/"+uuid.NewString(), `{"name":"Updated name"}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: uuid.NewString()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	APIUpdateWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a wish that does not exist", w.Code)
	}
}

func TestAPIUpdateWish_NotOwner(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	stranger := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("PUT", "/api/wishes/"+wish.ID.String(), `{"name":"Updated name"}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, stranger.ID, false))
	APIUpdateWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a non-owner/collaborator", w.Code)
	}
}

func TestAPIUpdateWish_NameTooShort(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("PUT", "/api/wishes/"+wish.ID.String(), `{"name":"Hi"}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	APIUpdateWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a too-short name", w.Code)
	}
}

func TestAPIUpdateWish_DuplicateName(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	other := createTestWish(t, owner.ID, wishlist.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("PUT", "/api/wishes/"+wish.ID.String(), `{"name":"`+other.Name+`"}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	APIUpdateWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a duplicate name; body=%s", w.Code, w.Body.String())
	}
}

func TestAPIUpdateWish_InvalidURL(t *testing.T) {
	for _, rawURL := range rejectedWishURLs {
		t.Run(rawURL, func(t *testing.T) {
			setupControllersDB(t)
			owner := createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			wish := createTestWish(t, owner.ID, wishlist.ID)

			w, ctx := wishCtx("PUT", "/api/wishes/"+wish.ID.String(), wishURLBody(t, wish.Name, rawURL))
			ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
			ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
			APIUpdateWish(ctx)
			if w.Code != 400 {
				t.Fatalf("status = %d, want 400 for URL %q; body=%s", w.Code, rawURL, w.Body.String())
			}
		})
	}
}

// --- APIGetWish ---

func TestAPIGetWish_Success(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("GET", "/api/wishes/"+wish.ID.String(), "")
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	APIGetWish(ctx)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
}

func TestAPIGetWish_InvalidID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	w, ctx := wishCtx("GET", "/api/wishes/not-a-uuid", "")
	ctx.Params = gin.Params{{Key: "wish_id", Value: "not-a-uuid"}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	APIGetWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a malformed wish id", w.Code)
	}
}

func TestAPIGetWish_NotMember(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	stranger := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("GET", "/api/wishes/"+wish.ID.String(), "")
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, stranger.ID, false))
	APIGetWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a non-member", w.Code)
	}
}

func TestAPIGetWish_UnknownWishlist(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	w, ctx := wishCtx("GET", "/api/wishes/"+uuid.NewString(), "")
	ctx.Params = gin.Params{{Key: "wish_id", Value: uuid.NewString()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	APIGetWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a wish with no matching wishlist; body=%s", w.Code, w.Body.String())
	}
}

func TestAPIGetWish_MembershipCheckDBFailure(t *testing.T) {
	// Migrate without the WishlistMembership/Group/GroupMembership tables so
	// database.VerifyUserMembershipToGroupMembershipToWishlist fails, after
	// GetWishlistIDFromWish and VerifyUserOwnershipToWishlist have already
	// succeeded (the wish exists and the caller isn't its owner).
	setupControllersDB(t, &models.User{}, &models.Wishlist{}, &models.Wish{})
	owner := createTestUser(t)
	stranger := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("GET", "/api/wishes/"+wish.ID.String(), "")
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, stranger.ID, false))
	APIGetWish(ctx)
	if w.Code != 500 {
		t.Fatalf("status = %d, want 500 when the wishlist_memberships table is unavailable; body=%s", w.Code, w.Body.String())
	}
}

// --- IsValidWishURL ---

func TestIsValidWishURL(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"https://example.com/path", true},
		{"http://example.com", true},
		{"HTTPS://EXAMPLE.COM/x?y=1#z", true},
		{"https://example.com:8443/a'b", true},
		{"http://localhost:8080/');alert('XSS_TEST');//", true},
		{"", false},
		{"%zz", false},
		{"notarealurl", false},
		{"http://:8080/", false},
		{"https://example.com/\tpath", false},
	}
	for _, rawURL := range rejectedWishURLs {
		cases = append(cases, struct {
			raw  string
			want bool
		}{rawURL, false})
	}

	for _, c := range cases {
		t.Run(c.raw, func(t *testing.T) {
			if got := IsValidWishURL(c.raw); got != c.want {
				t.Errorf("IsValidWishURL(%q) = %v, want %v", c.raw, got, c.want)
			}
		})
	}
}

// --- ConvertWishToWishObject branch coverage ---

func TestConvertWishToWishObject_WishlistOwnerClaimPurged(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	other := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wishlist = makeClaimable(t, wishlist)
	// Wish is owned by someone else on owner's wishlist (e.g. added by a collaborator).
	wish := createTestWish(t, other.ID, wishlist.ID)

	claim := models.WishClaim{UserID: other.ID, WishID: wish.ID, Enabled: true}
	claim.ID = uuid.New()
	if _, err := database.CreateWishClaimInDB(claim, nil); err != nil {
		t.Fatalf("failed to seed claim: %v", err)
	}

	wishObject, err := ConvertWishToWishObject(wish, &owner.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(wishObject.WishClaim) != 0 {
		t.Errorf("expected claim details purged for the wishlist owner, got %v", wishObject.WishClaim)
	}
}

func TestConvertWishToWishObject_HideClaimersAnonymizes(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	claimant := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wishlist = makeClaimable(t, wishlist)
	wishlist.HideClaimers = boolPtr(true)
	wishlist, err := database.UpdateWishlistInDB(wishlist)
	if err != nil {
		t.Fatalf("failed to set hide_claimers: %v", err)
	}
	wish := createTestWish(t, owner.ID, wishlist.ID)

	claim := models.WishClaim{UserID: claimant.ID, WishID: wish.ID, Enabled: true}
	claim.ID = uuid.New()
	if _, err := database.CreateWishClaimInDB(claim, nil); err != nil {
		t.Fatalf("failed to seed claim: %v", err)
	}

	// A stranger (not owner) still sees the claim exists, but not who made
	// it: not even the claimer's ID, which the group's member list resolves.
	stranger := createTestUser(t)
	wishObject, err := ConvertWishToWishObject(wish, &stranger.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(wishObject.WishClaim) != 1 {
		t.Fatalf("expected 1 claim, got %v", wishObject.WishClaim)
	}
	if user := wishObject.WishClaim[0].User; user.FirstName != "Hidden" || user.ID != uuid.Nil || user.Email != nil {
		t.Errorf("claimer = %+v, want an anonymous Hidden User", user)
	}

	// The claimer still recognises their own claim.
	wishObject, err = ConvertWishToWishObject(wish, &claimant.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(wishObject.WishClaim) != 1 || wishObject.WishClaim[0].User.ID != claimant.ID || wishObject.WishClaim[0].User.FirstName != "Hidden" {
		t.Errorf("claimer's own view = %+v, want their ID under the hidden name", wishObject.WishClaim)
	}
}

func TestConvertWishToWishObject_WithCategory(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	category := createTestWishCategory(t, wishlist.ID, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)
	wish.CategoryID = &category.ID
	updated, err := database.UpdateWishInDB(wish)
	if err != nil {
		t.Fatalf("failed to assign category: %v", err)
	}

	wishObject, err := ConvertWishToWishObject(updated, &owner.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if wishObject.Category == nil || wishObject.Category.Name != category.Name {
		t.Errorf("Category = %v, want %v", wishObject.Category, category.Name)
	}
}

// TestConvertWishToWishObject_DanglingWishlistIDErrors covers a wish whose
// WishlistID points at a wishlist that no longer exists. This used to panic
// (a nil-pointer dereference on *wishlist.Claimable), since
// database.GetWishlistByWishlistID returns a zero-value Wishlist with a nil
// Claimable and a false "found" bool rather than an error.
func TestConvertWishToWishObject_DanglingWishlistIDErrors(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	wish := models.Wish{Name: "Orphaned wish", Enabled: true, OwnerID: owner.ID, WishlistID: uuid.New()}
	wish.ID = uuid.New()
	if _, err := database.CreateWishInDB(wish); err != nil {
		t.Fatalf("failed to create wish: %v", err)
	}

	if _, err := ConvertWishToWishObject(wish, &owner.ID); err == nil {
		t.Error("expected an error for a wish with a dangling wishlist ID, got nil")
	}
}

func TestConvertWishesToWishObjects_SkipsUnconvertible(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	good := createTestWish(t, owner.ID, wishlist.ID)

	// A wish whose owner no longer exists can't be converted
	// (ConvertWishToWishObject needs to resolve the owner via GetUserInformation
	// first, which errors cleanly for an unknown user) - it should be skipped
	// rather than failing the whole batch.
	broken := models.Wish{Name: "Broken", Enabled: true, OwnerID: uuid.New(), WishlistID: wishlist.ID}
	broken.ID = uuid.New()
	if _, err := database.CreateWishInDB(broken); err != nil {
		t.Fatalf("failed to create broken wish: %v", err)
	}

	objects, err := ConvertWishesToWishObjects([]models.Wish{good, broken}, &owner.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(objects) != 1 || objects[0].Name != good.Name {
		t.Errorf("objects = %v, want exactly the one convertible wish", objects)
	}
}

// --- RegisterWish additional branches ---

func TestRegisterWish_InvalidNameCharacters(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), `{"name":"<script>bad</script>"}`)
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	RegisterWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for disallowed characters in the name", w.Code)
	}
}

func TestRegisterWish_InvalidNoteCharacters(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), `{"name":"A nice gift","note":"bad \"quote\""}`)
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	RegisterWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for disallowed characters in the note", w.Code)
	}
}

func TestRegisterWish_CategoryNameTooShort(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), `{"name":"A nice gift","category_name":"A"}`)
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	RegisterWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a too-short category name; body=%s", w.Code, w.Body.String())
	}
}

func TestRegisterWish_CategoryFromWrongWishlist(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	otherWishlist := createTestWishlist(t, owner.ID)
	category := createTestWishCategory(t, otherWishlist.ID, owner.ID)

	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), `{"name":"A nice gift","category_id":"`+category.ID.String()+`"}`)
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	RegisterWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a category belonging to a different wishlist", w.Code)
	}
}

func TestRegisterWish_WithExistingCategoryByID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	category := createTestWishCategory(t, wishlist.ID, owner.ID)

	w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), `{"name":"A nice gift","category_id":"`+category.ID.String()+`"}`)
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	RegisterWish(ctx)
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
}

// --- DeleteWish additional branches ---

func TestDeleteWish_CollaboratorSuccess(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("DELETE", "/api/wishes/"+wish.ID.String(), "")
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, collaborator.ID, false))
	DeleteWish(ctx)
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
}

func TestDeleteWish_UnknownID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)

	w, ctx := wishCtx("DELETE", "/api/wishes/"+uuid.NewString(), "")
	ctx.Params = gin.Params{{Key: "wish_id", Value: uuid.NewString()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	DeleteWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a nonexistent wish; body=%s", w.Code, w.Body.String())
	}
}

func TestDeleteWish_CleansUpEmptyCategory(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	category := createTestWishCategory(t, wishlist.ID, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)
	wish.CategoryID = &category.ID
	wish, err := database.UpdateWishInDB(wish)
	if err != nil {
		t.Fatalf("failed to assign category: %v", err)
	}

	w, ctx := wishCtx("DELETE", "/api/wishes/"+wish.ID.String(), "")
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	DeleteWish(ctx)
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}

	remaining, err := database.GetWishCategoryByID(category.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if remaining != nil {
		t.Errorf("expected the now-empty category to be cleaned up, got %v", remaining)
	}
}

func TestDeleteWish_ClaimableWithClaimNotifiesWithoutFailing(t *testing.T) {
	setupControllersDB(t)
	owner, claimant, _, wish := claimSetup(t)

	claim := models.WishClaim{UserID: claimant.ID, WishID: wish.ID, Enabled: true}
	claim.ID = uuid.New()
	if _, err := database.CreateWishClaimInDB(claim, nil); err != nil {
		t.Fatalf("failed to seed claim: %v", err)
	}

	w, ctx := wishCtx("DELETE", "/api/wishes/"+wish.ID.String(), "")
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	DeleteWish(ctx)
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
}

func TestDeleteWish_CollaboratorCheckDBFailure(t *testing.T) {
	// Migrate without the WishlistCollaborator table: someone who doesn't own
	// the wishlist is checked against it, and that check fails.
	setupControllersDB(t, &models.User{}, &models.Wishlist{}, &models.Wish{}, &models.WishClaim{}, &models.WishCategory{})
	owner := createTestUser(t)
	other := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("DELETE", "/api/wishes/"+wish.ID.String(), "")
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, other.ID, false))
	DeleteWish(ctx)
	if w.Code != 500 {
		t.Fatalf("status = %d, want 500 when the wishlist_collaborators table is unavailable; body=%s", w.Code, w.Body.String())
	}
}

// --- RegisterWishClaim / RemoveWishClaim additional branches ---

func TestRegisterWishClaim_WishNotFound(t *testing.T) {
	setupControllersDB(t)
	claimant := createTestUser(t)

	w, ctx := wishCtx("POST", "/api/wishes/"+uuid.NewString()+"/claim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: uuid.NewString()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, claimant.ID, false))
	RegisterWishClaim(ctx)
	if w.Code != 404 {
		t.Fatalf("status = %d, want 404 for a wish that doesn't exist", w.Code)
	}
}

// The owner can't claim on their own wishlist, even a collaborator's wish and
// even as a member of a group the list is shared with. They get the same
// answer whether or not the wish is claimed, so it tells them nothing.
func TestRegisterWishClaim_OwnerRefusedWhateverTheClaim(t *testing.T) {
	setupControllersDB(t)
	owner, claimant, wishlist, _ := claimSetup(t)
	collaborator := createTestUser(t)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, owner.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	free := createTestWish(t, collaborator.ID, wishlist.ID)
	claimed := createTestWish(t, collaborator.ID, wishlist.ID)
	wishTestSeedClaim(t, claimed.ID, claimant.ID)

	bodies := []string{}
	for _, wish := range []models.Wish{free, claimed} {
		w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/claim", `{}`)
		ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
		ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
		RegisterWishClaim(ctx)
		if w.Code != 400 {
			t.Fatalf("status = %d, want 400 for the wishlist owner; body=%s", w.Code, w.Body.String())
		}
		bodies = append(bodies, w.Body.String())
	}
	if bodies[0] != bodies[1] {
		t.Errorf("answers differ between a free and a claimed wish: %s / %s", bodies[0], bodies[1])
	}
	if isOnClaim(t, free.ID, owner.ID) {
		t.Error("the owner's claim was stored")
	}
}

// Someone already on a claim of the wish is told so, rather than offered a
// second claim. Two claims sent at once are kept apart in the database
// (TestCreateWishClaimInDBConcurrentClaims).
func TestRegisterWishClaim_SecondClaimIsAlreadyClaimed(t *testing.T) {
	setupControllersDB(t)
	_, claimant, _, wish := claimSetup(t)

	for round, want := range []int{201, 400} {
		w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/claim", `{}`)
		ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
		ctx.Request.Header.Set("Authorization", authHeader(t, claimant.ID, false))
		RegisterWishClaim(ctx)
		if w.Code != want {
			t.Fatalf("claim %d: status = %d, want %d; body=%s", round+1, w.Code, want, w.Body.String())
		}
		if want == 400 && parseWishBody(t, w)["error"] != "You have already claimed this wish." {
			t.Errorf("claim %d: body = %s, want 'You have already claimed this wish.'", round+1, w.Body.String())
		}
	}
	claims, err := database.GetWishClaimFromWish(wish.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(claims) != 1 || claims[0].User.ID != claimant.ID {
		t.Errorf("live claims = %+v, want only the claimant's first", claims)
	}
}

func TestRegisterWishClaim_DanglingWishlistID(t *testing.T) {
	// A wish placed on no real wishlist row is on no wishlist, like a wish
	// that doesn't exist.
	setupControllersDB(t, &models.User{}, &models.Wish{})
	owner := createTestUser(t)
	claimant := createTestUser(t)
	wish := models.Wish{Name: "Gift", Enabled: true, OwnerID: owner.ID, WishlistID: uuid.New()}
	wish.ID = uuid.New()
	created, err := database.CreateWishInDB(wish)
	if err != nil {
		t.Fatalf("failed to create wish: %v", err)
	}

	w, ctx := wishCtx("POST", "/api/wishes/"+created.ID.String()+"/claim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: created.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, claimant.ID, false))
	RegisterWishClaim(ctx)
	if w.Code != 404 {
		t.Fatalf("status = %d, want 404 for a wish with a dangling wishlist reference; body=%s", w.Code, w.Body.String())
	}
}

func TestRegisterWishClaim_ClaimTableMissing(t *testing.T) {
	// Migrate without the WishClaim table so database.CreateWishClaimInDB
	// fails, after every earlier ownership/membership check has passed.
	setupControllersDB(t, &models.User{}, &models.Wishlist{}, &models.WishlistMembership{}, &models.WishlistCollaborator{}, &models.Group{}, &models.GroupMembership{}, &models.Wish{})
	owner := createTestUser(t)
	claimant := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wishlist = makeClaimable(t, wishlist)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, claimant.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/claim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, claimant.ID, false))
	RegisterWishClaim(ctx)
	if w.Code != 500 {
		t.Fatalf("status = %d, want 500 when the wish_claims table is unavailable; body=%s", w.Code, w.Body.String())
	}
}

func TestRemoveWishClaim_WishNotFound(t *testing.T) {
	setupControllersDB(t)
	claimant := createTestUser(t)

	w, ctx := wishCtx("POST", "/api/wishes/"+uuid.NewString()+"/unclaim", `{}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: uuid.NewString()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, claimant.ID, false))
	RemoveWishClaim(ctx)
	if w.Code != 400 || parseWishBody(t, w)["error"] != "You cannot unclaim a wish you haven't claimed." {
		t.Fatalf("status = %d %s, want 400: nobody is on a claim of a wish that doesn't exist", w.Code, w.Body.String())
	}
}

// A claim can still be left after its list stops being claimable.
func TestRemoveWishClaim_NotClaimableWishlist(t *testing.T) {
	setupControllersDB(t)
	_, claimant, wishlist, wish := claimSetup(t)
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	wishlistTestSave(t, wishlist, func(w *models.Wishlist) { w.Claimable = boolPtr(false) })

	w := wishTestSend(t, wishTestReq{handler: RemoveWishClaim, method: "POST", body: `{"wishlist_id":"` + wishlist.ID.String() + `"}`, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, claimant.ID, false))
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200 for a list no longer claimable; body=%s", w.Code, w.Body.String())
	}
}

func TestRemoveWishClaim_SuccessWithWishlistID(t *testing.T) {
	setupControllersDB(t)
	_, claimant, wishlist, wish := claimSetup(t)

	claim := models.WishClaim{UserID: claimant.ID, WishID: wish.ID, Enabled: true}
	claim.ID = uuid.New()
	if _, err := database.CreateWishClaimInDB(claim, nil); err != nil {
		t.Fatalf("failed to seed claim: %v", err)
	}

	w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String()+"/unclaim", `{"wishlist_id":"`+wishlist.ID.String()+`"}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, claimant.ID, false))
	RemoveWishClaim(ctx)
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	body := parseWishBody(t, w)
	if _, ok := body["wishes"]; !ok {
		t.Error("expected the wishes list to be returned when wishlist_id is given")
	}
}

// --- APIUpdateWish additional branches ---

func TestAPIUpdateWish_InvalidNoteCharacters(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("PUT", "/api/wishes/"+wish.ID.String(), `{"name":"`+wish.Name+`","note":"bad \"quote\""}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	APIUpdateWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for disallowed characters in the note", w.Code)
	}
}

func TestAPIUpdateWish_PriceChange(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("PUT", "/api/wishes/"+wish.ID.String(), `{"name":"`+wish.Name+`","price":42.5}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	APIUpdateWish(ctx)
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}

	updated, err := database.GetWishByWishID(wish.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if updated.Price == nil || *updated.Price != 42.5 {
		t.Errorf("Price = %v, want 42.5", updated.Price)
	}
}

func TestAPIUpdateWish_ClearURL(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)
	wish.URL = "https://example.com"
	wish, err := database.UpdateWishInDB(wish)
	if err != nil {
		t.Fatalf("failed to seed a URL: %v", err)
	}

	w, ctx := wishCtx("PUT", "/api/wishes/"+wish.ID.String(), `{"name":"`+wish.Name+`","url":""}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	APIUpdateWish(ctx)
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201 (clearing the URL should not require it to parse); body=%s", w.Code, w.Body.String())
	}
}

func TestAPIUpdateWish_CollaboratorSuccess(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("PUT", "/api/wishes/"+wish.ID.String(), `{"name":"Updated by collaborator"}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, collaborator.ID, false))
	APIUpdateWish(ctx)
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
}

func TestAPIUpdateWish_CategoryNameTooShort(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w, ctx := wishCtx("PUT", "/api/wishes/"+wish.ID.String(), `{"name":"`+wish.Name+`","category_name":"A"}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	APIUpdateWish(ctx)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a too-short category name", w.Code)
	}
}

func TestAPIUpdateWish_MovingCategoryCleansUpEmptyOne(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	oldCategory := createTestWishCategory(t, wishlist.ID, owner.ID)
	newCategory := createTestWishCategory(t, wishlist.ID, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)
	wish.CategoryID = &oldCategory.ID
	wish, err := database.UpdateWishInDB(wish)
	if err != nil {
		t.Fatalf("failed to assign the original category: %v", err)
	}

	w, ctx := wishCtx("PUT", "/api/wishes/"+wish.ID.String(), `{"name":"`+wish.Name+`","category_id":"`+newCategory.ID.String()+`"}`)
	ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
	ctx.Request.Header.Set("Authorization", authHeader(t, owner.ID, false))
	APIUpdateWish(ctx)
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}

	remaining, err := database.GetWishCategoryByID(oldCategory.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if remaining != nil {
		t.Errorf("expected the now-empty old category to be cleaned up, got %v", remaining)
	}
}

func TestWishHandlersDatabaseErrors(t *testing.T) {
	wishParam := gin.Params{{Key: "wish_id", Value: "00000000-0000-0000-0000-00000000000a"}}
	runDatabaseErrorCases(t, []dbErrorCase{
		{name: "GetWishesFromWishlist", handler: GetWishesFromWishlist, method: "GET", path: "/api/auth/wishes?wishlist=00000000-0000-0000-0000-00000000000a"},
		{name: "RegisterWish", handler: RegisterWish, method: "POST", path: "/api/auth/wishes?wishlist=00000000-0000-0000-0000-00000000000a", body: `{"name":"Wish","note":"Note"}`},
		{name: "DeleteWish", handler: DeleteWish, method: "DELETE", path: "/api/auth/wishes/00000000-0000-0000-0000-00000000000a", params: wishParam},
		{name: "RegisterWishClaim", handler: RegisterWishClaim, method: "POST", path: "/api/auth/wishes/00000000-0000-0000-0000-00000000000a/claim", body: `{"wishlist_id":"00000000-0000-0000-0000-00000000000a"}`, params: wishParam},
		{name: "RemoveWishClaim", handler: RemoveWishClaim, method: "POST", path: "/api/auth/wishes/00000000-0000-0000-0000-00000000000a/unclaim", body: `{"wishlist_id":"00000000-0000-0000-0000-00000000000a"}`, params: wishParam},
		{name: "APIUpdateWish", handler: APIUpdateWish, method: "POST", path: "/api/auth/wishes/00000000-0000-0000-0000-00000000000a", body: `{"name":"Wish","note":"Note"}`, params: wishParam},
		{name: "APIGetWish", handler: APIGetWish, method: "GET", path: "/api/auth/wishes/00000000-0000-0000-0000-00000000000a", params: wishParam},
	})
}

func TestWishHandlersRequireAuth(t *testing.T) {
	wishParam := gin.Params{{Key: "wish_id", Value: "00000000-0000-0000-0000-00000000000a"}}
	runUnauthenticatedCases(t, []dbErrorCase{
		{name: "RegisterWish", handler: RegisterWish, method: "POST", path: "/api/auth/wishes?wishlist=00000000-0000-0000-0000-00000000000a", body: `{"name":"Wish"}`},
		{name: "DeleteWish", handler: DeleteWish, method: "DELETE", path: "/api/auth/wishes/00000000-0000-0000-0000-00000000000a", params: wishParam},
		{name: "RegisterWishClaim", handler: RegisterWishClaim, method: "POST", path: "/api/auth/wishes/00000000-0000-0000-0000-00000000000a/claim", body: `{"wishlist_id":"00000000-0000-0000-0000-00000000000a"}`, params: wishParam},
		{name: "APIUpdateWish", handler: APIUpdateWish, method: "POST", path: "/api/auth/wishes/00000000-0000-0000-0000-00000000000a", body: `{"name":"Wish"}`, params: wishParam},
		{name: "APIGetWish", handler: APIGetWish, method: "GET", path: "/api/auth/wishes/00000000-0000-0000-0000-00000000000a", params: wishParam},
	})
}

// --- Deeper branches: injected DB failures, sorting, images ---

// wishTestReq is one handler call, built by a fixture before any failure is
// injected so the fixture's own inserts aren't affected.
type wishTestReq struct {
	handler gin.HandlerFunc
	method  string
	path    string
	body    string
	params  gin.Params
	userID  uuid.UUID
}

// wishTestSend runs req as req.userID and returns the recorder.
func wishTestSend(t *testing.T, req wishTestReq, header string) *httptest.ResponseRecorder {
	t.Helper()
	path := req.path
	if path == "" {
		path = "/"
	}
	w, ctx := wishCtx(req.method, path, req.body)
	ctx.Params = req.params
	ctx.Request.Header.Set("Authorization", header)
	req.handler(ctx)
	return w
}

// wishTestFailCase injects a failure into one GORM operation and expects the
// handler to stop at the branch that reports it.
type wishTestFailCase struct {
	name    string
	fixture func(t *testing.T) wishTestReq
	op      string
	table   string
	skip    int
	want    int
	wantErr string
}

func wishTestRunFailures(t *testing.T, cases []wishTestFailCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			req := c.fixture(t)
			header := authHeader(t, req.userID, false)
			failDBOperation(t, c.op, c.table, c.skip)

			w := wishTestSend(t, req, header)
			if w.Code != c.want {
				t.Fatalf("status = %d, want %d; body=%s", w.Code, c.want, w.Body.String())
			}
			if got := parseWishBody(t, w)["error"]; got != c.wantErr {
				t.Errorf("error = %v, want %q", got, c.wantErr)
			}
		})
	}
}

// wishTestImageDir points wishImageDir at a fresh temp directory for the
// test, restoring the original afterwards.
func wishTestImageDir(t *testing.T) string {
	t.Helper()
	orig := wishImageDir
	t.Cleanup(func() { wishImageDir = orig })
	wishImageDir = filepath.Join(t.TempDir(), "wishes")
	return wishImageDir
}

// wishTestBlockImageDelete makes deleting wishID's image fail: a non-empty
// directory sits where the full-size image file would be, so os.Remove
// returns ENOTEMPTY rather than "not exist".
func wishTestBlockImageDelete(t *testing.T, wishID uuid.UUID) {
	t.Helper()
	dir := wishTestImageDir(t)
	blocker := imageFilePath(dir, wishID, false)
	if err := os.MkdirAll(blocker, 0755); err != nil {
		t.Fatalf("failed to create blocking dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(blocker, "keep"), []byte("x"), 0644); err != nil {
		t.Fatalf("failed to populate blocking dir: %v", err)
	}
}

// wishTestSeedClaim inserts an enabled claim by userID on wishID.
func wishTestSeedClaim(t *testing.T, wishID, userID uuid.UUID) {
	t.Helper()
	claim := models.WishClaim{UserID: userID, WishID: wishID, Enabled: true}
	claim.ID = uuid.New()
	if _, err := database.CreateWishClaimInDB(claim, nil); err != nil {
		t.Fatalf("failed to seed claim: %v", err)
	}
}

// wishTestWishNames returns the "name" of each entry in body["wishes"].
func wishTestWishNames(t *testing.T, body map[string]interface{}) []string {
	t.Helper()
	list, ok := body["wishes"].([]interface{})
	if !ok {
		t.Fatalf("wishes = %v, want a list", body["wishes"])
	}
	names := []string{}
	for _, entry := range list {
		names = append(names, entry.(map[string]interface{})["name"].(string))
	}
	return names
}

// wishTestCreateNamedWish inserts a wish with an explicit name and creation
// time, so tests can assert the handlers' newest-first ordering.
func wishTestCreateNamedWish(t *testing.T, ownerID, wishlistID uuid.UUID, name string, created time.Time) models.Wish {
	t.Helper()
	wish := models.Wish{Name: name, Enabled: true, OwnerID: ownerID, WishlistID: wishlistID}
	wish.ID = uuid.New()
	wish.CreatedAt = created
	wish.UpdatedAt = created
	createdWish, err := database.CreateWishInDB(wish)
	if err != nil {
		t.Fatalf("failed to create wish: %v", err)
	}
	return createdWish
}

func wishTestWishEnabled(t *testing.T, wishID uuid.UUID) bool {
	t.Helper()
	wish, err := database.GetWishByWishID(wishID)
	if err != nil {
		t.Fatalf("failed to look up wish: %v", err)
	}
	return wish != nil
}

func TestGetWishesFromWishlist_InjectedFailures(t *testing.T) {
	fixture := func(t *testing.T) wishTestReq {
		owner := createTestUser(t)
		wishlist := createTestWishlist(t, owner.ID)
		return wishTestReq{handler: GetWishesFromWishlist, method: "GET", path: "/api/wishes?wishlist=" + wishlist.ID.String(), userID: owner.ID}
	}
	wishTestRunFailures(t, []wishTestFailCase{
		{name: "access check", fixture: fixture, op: "query", table: "wishlists", want: 500, wantErr: "Failed to verify access to wishlist."},
		// The caller is the owner, so the access check reads wishlists once.
		{name: "owner lookup", fixture: fixture, op: "query", table: "wishlists", skip: 1, want: 500, wantErr: "Failed to get wishlist owner."},
	})
}

func TestGetWishesFromWishlist_CollaboratorsAndNewestFirst(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)
	now := time.Now()
	wishTestCreateNamedWish(t, owner.ID, wishlist.ID, "Older wish", now.Add(-time.Hour))
	wishTestCreateNamedWish(t, owner.ID, wishlist.ID, "Newer wish", now)

	w := wishTestSend(t, wishTestReq{handler: GetWishesFromWishlist, method: "GET", path: "/api/wishes?wishlist=" + wishlist.ID.String()}, authHeader(t, owner.ID, false))
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	body := parseWishBody(t, w)
	collabs, _ := body["collaborators"].([]interface{})
	if len(collabs) != 1 || collabs[0] != collaborator.ID.String() {
		t.Errorf("collaborators = %v, want [%s]", body["collaborators"], collaborator.ID)
	}
	if names := wishTestWishNames(t, body); len(names) != 2 || names[0] != "Newer wish" {
		t.Errorf("wishes = %v, want newest first", names)
	}
}

func TestConvertWishToWishObject_WishlistQueryFails(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)
	failDBOperation(t, "query", "wishlists", 0)

	if _, err := ConvertWishToWishObject(wish, nil); err == nil {
		t.Fatal("expected an error when the wishlist lookup fails")
	}
}

func TestConvertWishToWishObject_WishlistOwnerMissing(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlistOwner := createTestUser(t)
	wishlist := createTestWishlist(t, wishlistOwner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)
	// The wish owner is the first users lookup, the wishlist owner the second.
	failDBOperation(t, "query", "users", 1)

	if _, err := ConvertWishToWishObject(wish, nil); err == nil {
		t.Fatal("expected an error when the wishlist owner lookup fails")
	}
}

func TestConvertWishToWishObject_ImageStatErrorTreatedAsNoImage(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	// A regular file where the image directory should be makes os.Stat fail
	// with ENOTDIR, which isn't "not exist".
	orig := wishImageDir
	t.Cleanup(func() { wishImageDir = orig })
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0644); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}
	wishImageDir = file

	object, err := ConvertWishToWishObject(wish, nil)
	if err != nil {
		t.Fatalf("ConvertWishToWishObject: %v", err)
	}
	if object.Image {
		t.Error("Image = true, want false when the image can't be checked")
	}
}

func TestConvertWishToWishObject_CategoryLookupFailureSkipsCategory(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	category := createTestWishCategory(t, wishlist.ID, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)
	wish.CategoryID = &category.ID
	failDBOperation(t, "query", "wish_categories", 0)

	object, err := ConvertWishToWishObject(wish, nil)
	if err != nil {
		t.Fatalf("ConvertWishToWishObject: %v", err)
	}
	if object.Category != nil {
		t.Errorf("Category = %+v, want nil when the lookup fails", object.Category)
	}
}

func TestRegisterWish_InjectedFailures(t *testing.T) {
	fixture := func(body string) func(t *testing.T) wishTestReq {
		return func(t *testing.T) wishTestReq {
			owner := createTestUser(t)
			wishlist := createTestWishlist(t, owner.ID)
			return wishTestReq{handler: RegisterWish, method: "POST", path: "/api/wishes?wishlist=" + wishlist.ID.String(), body: body, userID: owner.ID}
		}
	}
	plain := fixture(`{"name":"A nice gift"}`)
	wishTestRunFailures(t, []wishTestFailCase{
		{name: "ownership check", fixture: plain, op: "query", table: "wishlists", want: 500, wantErr: "Failed to verify ownership of wishlist."},
		{name: "category resolution", fixture: fixture(`{"name":"A nice gift","category_name":"Books"}`), op: "query", table: "wish_categories", want: 500, wantErr: "Failed to resolve wish category."},
		{name: "create", fixture: plain, op: "create", table: "wishes", want: 500, wantErr: "Failed to create wishlist."},
		// The first wishes query is the unique-name check.
		{name: "list wishes", fixture: plain, op: "query", table: "wishes", skip: 1, want: 500, wantErr: "Failed to get wishes from database."},
	})
}

func TestRegisterWish_InvalidURLCharacters(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)

	w := wishTestSend(t, wishTestReq{handler: RegisterWish, method: "POST", path: "/api/wishes?wishlist=" + wishlist.ID.String(), body: `{"name":"A nice gift","url":"https://example.com/<b>"}`}, authHeader(t, owner.ID, false))
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
	if _, wishes, _ := database.GetWishesFromWishlist(wishlist.ID); len(wishes) != 0 {
		t.Errorf("expected no wish to be created, got %d", len(wishes))
	}
}

func TestRegisterWish_ReturnsWishesNewestFirst(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wishTestCreateNamedWish(t, owner.ID, wishlist.ID, "Existing wish", time.Now().Add(-time.Hour))

	w := wishTestSend(t, wishTestReq{handler: RegisterWish, method: "POST", path: "/api/wishes?wishlist=" + wishlist.ID.String(), body: `{"name":"Brand new wish"}`}, authHeader(t, owner.ID, false))
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
	if names := wishTestWishNames(t, parseWishBody(t, w)); len(names) != 2 || names[0] != "Brand new wish" {
		t.Errorf("wishes = %v, want the new wish first", names)
	}
}

func TestDeleteWish_InjectedFailures(t *testing.T) {
	fixture := func(t *testing.T) wishTestReq {
		owner := createTestUser(t)
		wishlist := createTestWishlist(t, owner.ID)
		wish := createTestWish(t, owner.ID, wishlist.ID)
		return wishTestReq{handler: DeleteWish, method: "DELETE", path: "/api/wishes/" + wish.ID.String(), params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}, userID: owner.ID}
	}
	wishTestRunFailures(t, []wishTestFailCase{
		{name: "wish lookup", fixture: fixture, op: "query", table: "wishes", want: 500, wantErr: "Failed to get wish."},
		{name: "wishlists lookup", fixture: fixture, op: "query", table: "wishlists", want: 500, wantErr: "Failed to get the wishlists of the wish."},
		{name: "ownership check", fixture: fixture, op: "query", table: "wishlists", skip: 1, want: 500, wantErr: "Failed to verify wishlist access."},
		{name: "placements lookup", fixture: fixture, op: "query", table: "wishlist_wishes", want: 500, wantErr: "Failed to delete wish."},
		{name: "disable wish", fixture: fixture, op: "update", table: "wishes", want: 500, wantErr: "Failed to delete wish."},
		{name: "list wishes", fixture: fixture, op: "query", table: "wishes", skip: 2, want: 500, wantErr: "Failed to get wishes from database."},
	})
}

func TestDeleteWish_ImageDeleteFailureIsNotFatal(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)
	wishTestBlockImageDelete(t, wish.ID)

	w := wishTestSend(t, wishTestReq{handler: DeleteWish, method: "DELETE", params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, owner.ID, false))
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201 even though the image couldn't be removed; body=%s", w.Code, w.Body.String())
	}
	if wishTestWishEnabled(t, wish.ID) {
		t.Error("expected the wish to be disabled")
	}
}

func TestDeleteWish_ReturnsRemainingWishesNewestFirst(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	now := time.Now()
	wishTestCreateNamedWish(t, owner.ID, wishlist.ID, "Older wish", now.Add(-2*time.Hour))
	wishTestCreateNamedWish(t, owner.ID, wishlist.ID, "Newer wish", now.Add(-time.Hour))
	doomed := createTestWish(t, owner.ID, wishlist.ID)

	w := wishTestSend(t, wishTestReq{handler: DeleteWish, method: "DELETE", params: gin.Params{{Key: "wish_id", Value: doomed.ID.String()}}}, authHeader(t, owner.ID, false))
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
	names := wishTestWishNames(t, parseWishBody(t, w))
	if len(names) != 2 || names[0] != "Newer wish" || names[1] != "Older wish" {
		t.Errorf("wishes = %v, want [Newer wish Older wish]", names)
	}
}

// Claimers are notified once the delete has answered, and the notification
// starts whether or not the wish was claimed, so the time a delete takes
// can't tell the owner or a collaborator which wishes were claimed.
func TestDeleteWish_NotifiesClaimersAfterAnsweringWhateverTheClaims(t *testing.T) {
	setupControllersDB(t)
	restoreConfig(t)
	config.ConfigFile.SMTPEnabled = true
	owner, claimant, wishlist, claimed := claimSetup(t)
	free := createTestWish(t, owner.ID, wishlist.ID)
	wishTestSeedClaim(t, claimed.ID, claimant.ID)

	started := make(chan uuid.UUID, 2)
	release := make(chan struct{})
	original := deletedWishNotifier
	t.Cleanup(func() { deletedWishNotifier = original })
	deletedWishNotifier = func(wish models.Wish, _ []models.Wishlist, _ []models.Wishlist, _ lostClaims) {
		started <- wish.ID
		<-release
	}
	defer close(release)

	header := authHeader(t, owner.ID, false)
	for _, wish := range []models.Wish{free, claimed} {
		w := wishTestSend(t, wishTestReq{handler: DeleteWish, method: "DELETE", params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, header)
		if w.Code != 201 {
			t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
		}
		select {
		case id := <-started:
			if id != wish.ID {
				t.Errorf("notified wish %s, want %s", id, wish.ID)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no notification started for %s", wish.Name)
		}
	}
}

// claimersOf returns everyone on a live claim of a wish.
func claimersOf(t *testing.T, wishID uuid.UUID) lostClaims {
	t.Helper()
	claims, err := database.GetWishClaimFromWish(wishID)
	if err != nil {
		t.Fatal(err)
	}
	people := []uuid.UUID{}
	for _, claim := range claims {
		for _, participant := range claim.Participants {
			people = append(people, participant.ID)
		}
	}
	return lostClaims{released: people}
}

// Only the claimer of a deleted wish is e-mailed, hidden claimers included.
func TestNotifyDeletedWishClaimersEmailsTheClaimer(t *testing.T) {
	setupControllersDB(t)
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	owner, claimant, wishlist, claimed := claimSetup(t)
	wishlistTestSave(t, wishlist, func(w *models.Wishlist) { w.HideClaimers = boolPtr(true) })
	free := createTestWish(t, owner.ID, wishlist.ID)
	wishTestSeedClaim(t, claimed.ID, claimant.ID)

	notifyDeletedWishClaimers(free, wishlistsOfWish(t, free.ID), nil, claimersOf(t, free.ID))
	if got := srv.messageCount(); got != 0 {
		t.Errorf("a free wish sent %d e-mails, want none", got)
	}
	notifyDeletedWishClaimers(claimed, wishlistsOfWish(t, claimed.ID), nil, claimersOf(t, claimed.ID))
	if got := srv.messageCount(); got != 1 {
		t.Errorf("a claimed wish sent %d e-mails, want one to its claimer", got)
	}
}

// The notification runs on its own after the answer, so its failures are
// only logged.
func TestNotifyDeletedWishClaimersFailuresAreNotFatal(t *testing.T) {
	cases := []struct {
		name  string
		op    string
		table string
		skip  int
	}{
		{name: "access check", op: "query", table: "wishlists"},
		{name: "participant lookup", op: "query", table: "users"},
		{name: "claimant lookup", op: "query", table: "users", skip: 1},
		{name: "list check", op: "query", table: "wishlists", skip: 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			_, claimant, _, wish := claimSetup(t)
			wishTestSeedClaim(t, wish.ID, claimant.ID)
			wishlists, claimers := wishlistsOfWish(t, wish.ID), claimersOf(t, wish.ID)
			failDBOperation(t, c.op, c.table, c.skip)
			notifyDeletedWishClaimers(wish, wishlists, nil, claimers)
		})
	}
}

func TestRegisterWishClaim_InjectedFailures(t *testing.T) {
	fixture := func(t *testing.T) wishTestReq {
		_, claimant, wishlist, wish := claimSetup(t)
		return wishTestReq{handler: RegisterWishClaim, method: "POST", body: `{"wishlist_id":"` + wishlist.ID.String() + `"}`, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}, userID: claimant.ID}
	}
	wishTestRunFailures(t, []wishTestFailCase{
		{name: "wishlist lookup", fixture: fixture, op: "query", table: "wishlists", want: 500, wantErr: "Failed to get wishlist."},
		{name: "ownership check", fixture: fixture, op: "query", table: "wishlists", skip: 1, want: 500, wantErr: "Failed to verify ownership of wishlist."},
		{name: "membership check", fixture: fixture, op: "query", table: "wishlist_memberships", want: 500, wantErr: "Failed to verify membership to wishlist."},
		// The check that the caller manages none of the wish's lists is the
		// first query of wishlist_wishes.
		{name: "collaborator check", fixture: fixture, op: "query", table: "wishlist_wishes", want: 500, wantErr: "Failed to verify wishlist collaborator status."},
		{name: "create claim", fixture: fixture, op: "create", table: "wish_claims", want: 500, wantErr: "Failed to create claim."},
		// The first query of wishes is the claim reading the wish's quantity.
		{name: "read quantity", fixture: fixture, op: "query", table: "wishes", want: 500, wantErr: "Failed to create claim."},
		{name: "list wishes", fixture: fixture, op: "query", table: "wishes", skip: 2, want: 500, wantErr: "Failed to get wishes from database."},
	})
}

func TestRegisterWishClaim_ReturnsWishesNewestFirst(t *testing.T) {
	setupControllersDB(t)
	owner, claimant, wishlist, wish := claimSetup(t)
	wishTestCreateNamedWish(t, owner.ID, wishlist.ID, "Older wish", time.Now().Add(-time.Hour))

	w := wishTestSend(t, wishTestReq{handler: RegisterWishClaim, method: "POST", body: `{"wishlist_id":"` + wishlist.ID.String() + `"}`, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, claimant.ID, false))
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
	names := wishTestWishNames(t, parseWishBody(t, w))
	if len(names) != 2 || names[0] != wish.Name {
		t.Errorf("wishes = %v, want %q first", names, wish.Name)
	}
	if !isOnClaim(t, wish.ID, claimant.ID) {
		t.Error("expected the wish to be claimed")
	}
}

func TestRemoveWishClaim_InjectedFailures(t *testing.T) {
	fixture := func(t *testing.T) wishTestReq {
		_, claimant, wishlist, wish := claimSetup(t)
		wishTestSeedClaim(t, wish.ID, claimant.ID)
		return wishTestReq{handler: RemoveWishClaim, method: "POST", body: `{"wishlist_id":"` + wishlist.ID.String() + `"}`, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}, userID: claimant.ID}
	}
	wishTestRunFailures(t, []wishTestFailCase{
		{name: "wishlist lookup", fixture: fixture, op: "query", table: "wishlists", want: 500, wantErr: "Failed to get wishlist."},
		{name: "ownership check", fixture: fixture, op: "query", table: "wishlists", skip: 1, want: 500, wantErr: "Failed to verify access to wishlist."},
		{name: "membership check", fixture: fixture, op: "query", table: "wishlist_memberships", want: 500, wantErr: "Failed to verify access to wishlist."},
		{name: "delete claim", fixture: fixture, op: "update", table: "wish_claims", want: 500, wantErr: "Failed to delete claim."},
		{name: "list wishes", fixture: fixture, op: "query", table: "wishes", want: 500, wantErr: "Failed to get wishes from database."},
	})
}

func TestRemoveWishClaim_DanglingWishlistID(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	claimant := createTestUser(t)
	wish := models.Wish{Name: "Gift", Enabled: true, OwnerID: owner.ID, WishlistID: uuid.New()}
	wish.ID = uuid.New()
	if _, err := database.CreateWishInDB(wish); err != nil {
		t.Fatalf("failed to create wish: %v", err)
	}

	wishTestSeedClaim(t, wish.ID, claimant.ID)

	// Naming the list it no longer has changes nothing...
	w := wishTestSend(t, wishTestReq{handler: RemoveWishClaim, method: "POST", body: `{"wishlist_id":"` + wish.WishlistID.String() + `"}`, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, claimant.ID, false))
	if w.Code != 404 {
		t.Fatalf("status = %d, want 404 for a wishlist the wish isn't on; body=%s", w.Code, w.Body.String())
	}
	// ...but its claimer, who can see none of its lists, can still leave.
	w = wishTestSend(t, wishTestReq{handler: RemoveWishClaim, method: "POST", body: `{}`, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, claimant.ID, false))
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200 for a claimer who can't see the wish; body=%s", w.Code, w.Body.String())
	}
}

func TestRemoveWishClaim_NotMember(t *testing.T) {
	setupControllersDB(t)
	_, _, _, wish := claimSetup(t)
	stranger := createTestUser(t)

	w := wishTestSend(t, wishTestReq{handler: RemoveWishClaim, method: "POST", body: `{}`, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, stranger.ID, false))
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 for a non-member, who is on no claim; body=%s", w.Code, w.Body.String())
	}
}

func TestRemoveWishClaim_ReturnsWishesNewestFirst(t *testing.T) {
	setupControllersDB(t)
	owner, claimant, wishlist, wish := claimSetup(t)
	wishTestCreateNamedWish(t, owner.ID, wishlist.ID, "Older wish", time.Now().Add(-time.Hour))
	wishTestSeedClaim(t, wish.ID, claimant.ID)

	w := wishTestSend(t, wishTestReq{handler: RemoveWishClaim, method: "POST", body: `{"wishlist_id":"` + wishlist.ID.String() + `"}`, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, claimant.ID, false))
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	names := wishTestWishNames(t, parseWishBody(t, w))
	if len(names) != 2 || names[0] != wish.Name {
		t.Errorf("wishes = %v, want %q first", names, wish.Name)
	}
	if isOnClaim(t, wish.ID, claimant.ID) {
		t.Error("expected the claim to be removed")
	}
}

// wishTestUpdateFixture builds an APIUpdateWish call by the wish's owner;
// body is formatted with the wish's current name so it only changes what the
// test intends to.
func wishTestUpdateFixture(bodyFormat string) func(t *testing.T) wishTestReq {
	return func(t *testing.T) wishTestReq {
		owner := createTestUser(t)
		wishlist := createTestWishlist(t, owner.ID)
		wish := createTestWish(t, owner.ID, wishlist.ID)
		return wishTestReq{handler: APIUpdateWish, method: "POST", body: fmt.Sprintf(bodyFormat, wish.Name), params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}, userID: owner.ID}
	}
}

func TestAPIUpdateWish_InjectedFailures(t *testing.T) {
	same := wishTestUpdateFixture(`{"name":%q}`)
	wishTestRunFailures(t, []wishTestFailCase{
		{name: "wishlists lookup", fixture: same, op: "query", table: "wishlists", want: 500, wantErr: "Failed to get the wishlists of the wish."},
		{name: "ownership check", fixture: same, op: "query", table: "wishlists", skip: 1, want: 500, wantErr: "Failed to verify wishlist access."},
		{name: "placement lookup", fixture: same, op: "query", table: "wishlist_wishes", want: 500, wantErr: "Failed to get wish."},
		// The first wishes query loads the original wish.
		{name: "unique name check", fixture: wishTestUpdateFixture(`{"name":"Renamed %s"}`), op: "query", table: "wishes", skip: 1, want: 500, wantErr: "Failed to verify wish name."},
		{name: "category resolution", fixture: wishTestUpdateFixture(`{"name":%q,"category_name":"Books"}`), op: "query", table: "wish_categories", want: 500, wantErr: "Failed to resolve wish category."},
		{name: "save wish", fixture: same, op: "update", table: "wishes", want: 500, wantErr: "Failed to update wish in database."},
		{name: "convert wish", fixture: same, op: "query", table: "users", want: 500, wantErr: "Failed to convert wish to wish object."},
		{name: "list wishes", fixture: same, op: "query", table: "wishes", skip: 2, want: 500, wantErr: "Failed to get wishes from database."},
	})
}

func TestAPIUpdateWish_InvalidCharacters(t *testing.T) {
	cases := []struct {
		name       string
		bodyFormat string
	}{
		{name: "name", bodyFormat: `{"name":"Bad <name> %s"}`},
		{name: "url", bodyFormat: `{"name":%q,"url":"https://example.com/<b>"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			req := wishTestUpdateFixture(c.bodyFormat)(t)
			w := wishTestSend(t, req, authHeader(t, req.userID, false))
			if w.Code != 400 {
				t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
			}
		})
	}
}

func TestAPIUpdateWish_InvalidImageData(t *testing.T) {
	setupControllersDB(t)
	wishTestImageDir(t)
	req := wishTestUpdateFixture(`{"name":%q,"image_data":"not-valid-base64-image-data"}`)(t)

	w := wishTestSend(t, req, authHeader(t, req.userID, false))
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
	if got := parseWishBody(t, w)["error"]; got != "Invalid Base64 string." {
		t.Errorf("error = %v, want %q", got, "Invalid Base64 string.")
	}
}

func TestAPIUpdateWish_ImageDelete(t *testing.T) {
	setupControllersDB(t)
	dir := wishTestImageDir(t)
	req := wishTestUpdateFixture(`{"name":%q,"image_delete":true}`)(t)
	wishID := uuid.MustParse(req.params[0].Value)
	for _, thumbnail := range []bool{false, true} {
		path := imageFilePath(dir, wishID, thumbnail)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatalf("failed to create image dir: %v", err)
		}
		if err := os.WriteFile(path, []byte("jpeg"), 0644); err != nil {
			t.Fatalf("failed to seed image: %v", err)
		}
	}

	w := wishTestSend(t, req, authHeader(t, req.userID, false))
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
	if exists, _ := CheckIfWishImageExists(wishID); exists {
		t.Error("expected the wish image to be removed")
	}
}

func TestAPIUpdateWish_ImageDeleteFailure(t *testing.T) {
	setupControllersDB(t)
	req := wishTestUpdateFixture(`{"name":%q,"image_delete":true}`)(t)
	wishTestBlockImageDelete(t, uuid.MustParse(req.params[0].Value))

	w := wishTestSend(t, req, authHeader(t, req.userID, false))
	if w.Code != 500 {
		t.Fatalf("status = %d, want 500; body=%s", w.Code, w.Body.String())
	}
}

func TestAPIUpdateWish_ReturnsWishesNewestFirst(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wishTestCreateNamedWish(t, owner.ID, wishlist.ID, "Older wish", time.Now().Add(-time.Hour))
	wish := createTestWish(t, owner.ID, wishlist.ID)

	w := wishTestSend(t, wishTestReq{handler: APIUpdateWish, method: "POST", body: `{"name":"Updated wish name"}`, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, owner.ID, false))
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
	names := wishTestWishNames(t, parseWishBody(t, w))
	if len(names) != 2 || names[0] != "Updated wish name" {
		t.Errorf("wishes = %v, want the updated wish first", names)
	}
}

func TestAPIGetWish_InjectedFailures(t *testing.T) {
	fixture := func(t *testing.T) wishTestReq {
		owner := createTestUser(t)
		wishlist := createTestWishlist(t, owner.ID)
		wish := createTestWish(t, owner.ID, wishlist.ID)
		return wishTestReq{handler: APIGetWish, method: "GET", params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}, userID: owner.ID}
	}
	wishTestRunFailures(t, []wishTestFailCase{
		{name: "wishlists lookup", fixture: fixture, op: "query", table: "wishlists", want: 500, wantErr: "Failed to get wishlist."},
		{name: "access check", fixture: fixture, op: "query", table: "wishlists", skip: 1, want: 500, wantErr: "Failed to verify access to wishlist."},
		{name: "wish lookup", fixture: fixture, op: "query", table: "wishes", want: 500, wantErr: "Failed to get wish from database."},
		{name: "convert wish", fixture: fixture, op: "query", table: "users", want: 500, wantErr: "Failed to convert wish to wish object."},
	})
}

func TestAPIGetWish_WishDisappearsMidRequest(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)
	header := authHeader(t, owner.ID, false)

	// Disable the wish just before the access check - after the handler has
	// resolved its wishlist, but before it loads the wish itself.
	onDBOperation(t, "query", "wishlists", 1, func(tx *gorm.DB) {
		if err := tx.Exec("UPDATE wishes SET enabled = ? WHERE id = ?", false, wish.ID).Error; err != nil {
			t.Errorf("failed to disable wish: %v", err)
		}
	})

	w := wishTestSend(t, wishTestReq{handler: APIGetWish, method: "GET", params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, header)
	if w.Code != 404 {
		t.Fatalf("status = %d, want 404; body=%s", w.Code, w.Body.String())
	}
	if got := parseWishBody(t, w)["error"]; got != "Failed to find wish in the database." {
		t.Errorf("error = %v, want %q", got, "Failed to find wish in the database.")
	}
}

// NotifyWishDeleted is shared by the web app and the MCP server's delete_wish,
// and only tells claimers when e-mail is set up.
func TestNotifyWishDeletedOnlyWithSMTP(t *testing.T) {
	setupControllersDB(t)
	for _, smtpEnabled := range []bool{false, true} {
		restoreConfig(t)
		config.ConfigFile.SMTPEnabled = smtpEnabled

		started := make(chan uuid.UUID, 1)
		original := deletedWishNotifier
		t.Cleanup(func() { deletedWishNotifier = original })
		deletedWishNotifier = func(wish models.Wish, _ []models.Wishlist, _ []models.Wishlist, _ lostClaims) { started <- wish.ID }

		wish := models.Wish{}
		wish.ID = uuid.New()
		NotifyWishDeleted(wish, nil, nil)

		select {
		case id := <-started:
			if !smtpEnabled {
				t.Errorf("notified %s with e-mail off", id)
			} else if id != wish.ID {
				t.Errorf("notified %s, want %s", id, wish.ID)
			}
		case <-time.After(time.Second):
			if smtpEnabled {
				t.Error("no notification with e-mail on")
			}
		}
		deletedWishNotifier = original
	}
}

func TestCollaboratorCannotModifyWishesOnDeletedWishlist(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)
	wish := createTestWish(t, owner.ID, wishlist.ID)

	if err := database.DeleteWishlist(wishlist.ID); err != nil {
		t.Fatalf("failed to delete wishlist: %v", err)
	}

	collabHeader := authHeader(t, collaborator.ID, false)

	t.Run("RegisterWish", func(t *testing.T) {
		w, ctx := wishCtx("POST", "/api/wishes?wishlist="+wishlist.ID.String(), `{"name":"Should fail wish"}`)
		ctx.Request.Header.Set("Authorization", collabHeader)
		RegisterWish(ctx)
		if w.Code != 400 {
			t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
		}
		unique, err := database.VerifyUniqueWishNameInWishlist("Should fail wish", wishlist.ID)
		if err != nil || !unique {
			t.Errorf("expected no wish to be created on deleted wishlist (unique=%v, err=%v)", unique, err)
		}
	})

	t.Run("APIUpdateWish", func(t *testing.T) {
		w, ctx := wishCtx("POST", "/api/wishes/"+wish.ID.String(), `{"name":"Renamed wish"}`)
		ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
		ctx.Request.Header.Set("Authorization", collabHeader)
		APIUpdateWish(ctx)
		if w.Code != 400 {
			t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
		}
		after, err := database.GetWishByWishID(wish.ID)
		if err != nil || after == nil || after.Name != wish.Name {
			t.Errorf("wish after rejected update = %+v (err=%v), want name %q", after, err, wish.Name)
		}
	})

	t.Run("DeleteWish", func(t *testing.T) {
		w, ctx := wishCtx("DELETE", "/api/wishes/"+wish.ID.String(), "")
		ctx.Params = gin.Params{{Key: "wish_id", Value: wish.ID.String()}}
		ctx.Request.Header.Set("Authorization", collabHeader)
		DeleteWish(ctx)
		if w.Code != 400 {
			t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
		}
		after, err := database.GetWishByWishID(wish.ID)
		if err != nil || after == nil || !after.Enabled {
			t.Errorf("wish after rejected delete = %+v (err=%v), want enabled", after, err)
		}
	})
}

// A deleted wishlist's wishes are hidden from everyone who could see them while
// it was live. Each access check refuses a deleted wishlist on its own, with no
// separate lookup in userCanViewWishlist.
func TestGetWishesFromWishlist_DeletedWishlistRefusesEveryViewer(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	member := createTestUser(t)
	collaborator := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	group := createTestGroup(t, owner.ID)
	addGroupMembership(t, group.ID, member.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	addWishCollaborator(t, wishlist.ID, collaborator.ID)
	createTestWish(t, owner.ID, wishlist.ID)

	viewers := map[string]uuid.UUID{"owner": owner.ID, "group member": member.ID, "collaborator": collaborator.ID}
	req := wishTestReq{handler: GetWishesFromWishlist, method: "GET", path: "/api/wishes?wishlist=" + wishlist.ID.String()}
	for name, userID := range viewers {
		if w := wishTestSend(t, req, authHeader(t, userID, false)); w.Code != 200 {
			t.Fatalf("%s before delete: status = %d, want 200; body=%s", name, w.Code, w.Body.String())
		}
	}

	if err := database.DeleteWishlist(wishlist.ID); err != nil {
		t.Fatalf("failed to delete wishlist: %v", err)
	}

	for name, userID := range viewers {
		w := wishTestSend(t, req, authHeader(t, userID, false))
		if w.Code != 400 {
			t.Errorf("%s after delete: status = %d, want 400; body=%s", name, w.Code, w.Body.String())
		}
	}
}

// A wishlist deleted between the access check and the owner lookup is a 400,
// not a 500.
func TestGetWishesFromWishlist_WishlistDeletedMidRequest(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	// The owner's access check is the first wishlists query; the owner lookup
	// is the second.
	onDBOperation(t, "query", "wishlists", 1, func(tx *gorm.DB) {
		if err := tx.Exec("UPDATE wishlists SET enabled = ? WHERE id = ?", false, wishlist.ID).Error; err != nil {
			t.Errorf("failed to disable wishlist: %v", err)
		}
	})

	w := wishTestSend(t, wishTestReq{handler: GetWishesFromWishlist, method: "GET", path: "/api/wishes?wishlist=" + wishlist.ID.String()}, authHeader(t, owner.ID, false))
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
	if got := parseWishBody(t, w)["error"]; got != "Failed to find wishlist." {
		t.Errorf("error = %v", got)
	}
}

// wishlistsOfWish returns the live wishlists a wish is on.
func wishlistsOfWish(t *testing.T, wishID uuid.UUID) []models.Wishlist {
	t.Helper()
	wishlists, err := database.GetWishlistsByWishID(wishID)
	if err != nil {
		t.Fatalf("failed to get the wishlists of the wish: %v", err)
	}
	return wishlists
}

// --- A wish on several wishlists (#183) ---

// sharedWishFixture is a wish on two of its owner's claimable wishlists, each
// shared with its own group, with a collaborator on the first list only.
type sharedWishFixture struct {
	owner, collaborator, memberA, memberB models.User
	listA, listB                          models.Wishlist
	wish                                  models.Wish
}

func sharedWishSetup(t *testing.T) sharedWishFixture {
	t.Helper()
	f := sharedWishFixture{
		owner:        createTestUser(t),
		collaborator: createTestUser(t),
		memberA:      createTestUser(t),
		memberB:      createTestUser(t),
	}
	f.listA = makeClaimable(t, createTestWishlist(t, f.owner.ID))
	f.listB = makeClaimable(t, createTestWishlist(t, f.owner.ID))
	groupA := createTestGroup(t, f.owner.ID)
	addGroupMembership(t, groupA.ID, f.memberA.ID)
	addWishlistMembership(t, f.listA.ID, groupA.ID)
	groupB := createTestGroup(t, f.owner.ID)
	addGroupMembership(t, groupB.ID, f.memberB.ID)
	addWishlistMembership(t, f.listB.ID, groupB.ID)
	addWishCollaborator(t, f.listA.ID, f.collaborator.ID)

	f.wish = createTestWish(t, f.owner.ID, f.listA.ID)
	if err := database.AddWishToWishlist(f.wish.ID, f.listB.ID, nil); err != nil {
		t.Fatalf("failed to put the wish on the second list: %v", err)
	}
	return f
}

func wishPlacementParams(wishID, wishlistID uuid.UUID) gin.Params {
	return gin.Params{{Key: "wish_id", Value: wishID.String()}, {Key: "wishlist_id", Value: wishlistID.String()}}
}

// wishesOnList returns the wishes of a wishlist as the user sees them.
func wishesOnList(t *testing.T, wishlistID, userID uuid.UUID) []interface{} {
	t.Helper()
	w := wishTestSend(t, wishTestReq{handler: GetWishesFromWishlist, method: "GET", path: "/api/wishes?wishlist=" + wishlistID.String()}, authHeader(t, userID, false))
	if w.Code != 200 {
		t.Fatalf("GetWishesFromWishlist status = %d; body=%s", w.Code, w.Body.String())
	}
	wishes, _ := parseWishBody(t, w)["wishes"].([]interface{})
	return wishes
}

func TestSharedWishShowsOnEachListWithItsOwnCategory(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	categoryB := createTestWishCategory(t, f.listB.ID, f.owner.ID)
	onB, err := database.GetWishOnWishlist(f.wish.ID, f.listB.ID)
	if err != nil || onB == nil {
		t.Fatalf("GetWishOnWishlist = (%v, %v)", onB, err)
	}
	onB.CategoryID = &categoryB.ID
	if _, err := database.UpdateWishInDB(*onB); err != nil {
		t.Fatalf("failed to categorise the wish on list B: %v", err)
	}

	onA := wishesOnList(t, f.listA.ID, f.owner.ID)
	if len(onA) != 1 || onA[0].(map[string]interface{})["category"] != nil {
		t.Errorf("list A = %v, want the wish without a category", onA)
	}
	wishOnB := wishesOnList(t, f.listB.ID, f.owner.ID)
	if len(wishOnB) != 1 {
		t.Fatalf("list B = %v, want the wish", wishOnB)
	}
	shown := wishOnB[0].(map[string]interface{})
	if category, _ := shown["category"].(map[string]interface{}); category == nil || category["id"] != categoryB.ID.String() {
		t.Errorf("category on list B = %v, want %s", shown["category"], categoryB.ID)
	}
	if shown["wishlist_count"] != float64(2) || shown["editable_everywhere"] != true || len(shown["wishlists"].([]interface{})) != 2 {
		t.Errorf("owner sees (count %v, editable %v, lists %v), want both lists", shown["wishlist_count"], shown["editable_everywhere"], shown["wishlists"])
	}

	// A group member doesn't learn about the owner's other lists, and the
	// collaborator on list A learns there is one they can't change or see.
	member := wishesOnList(t, f.listB.ID, f.memberB.ID)[0].(map[string]interface{})
	if member["wishlist_count"] != float64(0) || len(member["wishlists"].([]interface{})) != 0 {
		t.Errorf("group member sees (count %v, lists %v), want nothing", member["wishlist_count"], member["wishlists"])
	}
	collaborator := wishesOnList(t, f.listA.ID, f.collaborator.ID)[0].(map[string]interface{})
	if collaborator["wishlist_count"] != float64(2) || collaborator["editable_everywhere"] != false || len(collaborator["wishlists"].([]interface{})) != 1 {
		t.Errorf("collaborator sees (count %v, editable %v, lists %v), want 2, false and only list A", collaborator["wishlist_count"], collaborator["editable_everywhere"], collaborator["wishlists"])
	}
}

func TestAddWishToWishlist(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	listC := createTestWishlist(t, f.owner.ID)
	add := func(userID, wishID, wishlistID uuid.UUID) *httptest.ResponseRecorder {
		return wishTestSend(t, wishTestReq{handler: AddWishToWishlist, method: "POST", params: wishPlacementParams(wishID, wishlistID)}, authHeader(t, userID, false))
	}

	w := add(f.owner.ID, f.wish.ID, listC.ID)
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
	if wishes := wishesOnList(t, listC.ID, f.owner.ID); len(wishes) != 1 {
		t.Errorf("list C = %v, want the wish", wishes)
	}
	options := parseWishBody(t, w)["wishlists"].([]interface{})
	placed := 0
	for _, option := range options {
		if option.(map[string]interface{})["placed"] == true {
			placed++
		}
	}
	if len(options) != 3 || placed != 3 {
		t.Errorf("options = %v, want the owner's three lists, all ticked", options)
	}

	if w := add(f.owner.ID, f.wish.ID, listC.ID); w.Code != 400 || parseWishBody(t, w)["error"] != "The wish is already on that wishlist." {
		t.Errorf("adding twice = %d %s, want 400", w.Code, w.Body.String())
	}

	// A name already on the list is refused, as creating it there would be.
	listD := createTestWishlist(t, f.owner.ID)
	clash := createTestWish(t, f.owner.ID, listD.ID)
	clash.Name = f.wish.Name
	if _, err := database.UpdateWishInDB(clash); err != nil {
		t.Fatalf("failed to rename wish: %v", err)
	}
	if w := add(f.owner.ID, f.wish.ID, listD.ID); w.Code != 400 || parseWishBody(t, w)["error"] != "There is already a wish with that name in that wishlist." {
		t.Errorf("adding onto a name clash = %d %s, want 400", w.Code, w.Body.String())
	}

	// The collaborator may change list A and their own list, but the wish's
	// owner doesn't manage the collaborator's list, so it can't go there.
	collaboratorList := createTestWishlist(t, f.collaborator.ID)
	if w := add(f.collaborator.ID, f.wish.ID, collaboratorList.ID); w.Code != 400 || parseWishBody(t, w)["error"] != "The wish's owner doesn't own or collaborate on that wishlist." {
		t.Errorf("adding onto a list the wish's owner doesn't manage = %d %s, want 400", w.Code, w.Body.String())
	}
	// Someone who may change none of the wish's lists can't spread it.
	if w := add(f.memberA.ID, f.wish.ID, listD.ID); w.Code != 400 {
		t.Errorf("adding by a group member = %d %s, want 400", w.Code, w.Body.String())
	}
	// And the collaborator can't put it on an owner's list they don't help with.
	if w := add(f.collaborator.ID, f.wish.ID, listD.ID); w.Code != 400 || parseWishBody(t, w)["error"] != "You are not an owner or collaborator of that wishlist." {
		t.Errorf("adding onto a list the collaborator can't change = %d %s, want 400", w.Code, w.Body.String())
	}
}

func TestGetWishPlacementOptions(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	createTestWishlist(t, f.owner.ID)

	w := wishTestSend(t, wishTestReq{handler: GetWishPlacementOptions, method: "GET", params: gin.Params{{Key: "wish_id", Value: f.wish.ID.String()}}}, authHeader(t, f.collaborator.ID, false))
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	body := parseWishBody(t, w)
	options := body["wishlists"].([]interface{})
	if len(options) != 1 || options[0].(map[string]interface{})["id"] != f.listA.ID.String() || body["hidden_wishlists"] != float64(1) {
		t.Errorf("collaborator's options = %v (hidden %v), want only list A and one hidden list", options, body["hidden_wishlists"])
	}

	if w := wishTestSend(t, wishTestReq{handler: GetWishPlacementOptions, method: "GET", params: gin.Params{{Key: "wish_id", Value: f.wish.ID.String()}}}, authHeader(t, f.memberA.ID, false)); w.Code != 400 {
		t.Errorf("group member status = %d, want 400", w.Code)
	}
}

func TestRemoveWishFromWishlist(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	remove := func(userID, wishlistID uuid.UUID) *httptest.ResponseRecorder {
		return wishTestSend(t, wishTestReq{handler: RemoveWishFromWishlist, method: "DELETE", params: wishPlacementParams(f.wish.ID, wishlistID)}, authHeader(t, userID, false))
	}

	// The collaborator on list A can't touch list B, but may take the wish
	// off list A; it stays on list B.
	if w := remove(f.collaborator.ID, f.listB.ID); w.Code != 400 {
		t.Errorf("collaborator removing from list B = %d, want 400", w.Code)
	}
	w := remove(f.collaborator.ID, f.listA.ID)
	if w.Code != 200 || parseWishBody(t, w)["wish_deleted"] != false {
		t.Fatalf("collaborator removing from list A = %d %s, want 200", w.Code, w.Body.String())
	}
	if wishes := wishesOnList(t, f.listA.ID, f.owner.ID); len(wishes) != 0 {
		t.Errorf("list A = %v, want it empty", wishes)
	}
	if wishes := wishesOnList(t, f.listB.ID, f.owner.ID); len(wishes) != 1 {
		t.Errorf("list B = %v, want the wish kept", wishes)
	}
	if w := remove(f.owner.ID, f.listA.ID); w.Code != 400 {
		t.Errorf("removing again = %d, want 400", w.Code)
	}

	// Taking it off its last list deletes it.
	w = remove(f.owner.ID, f.listB.ID)
	if w.Code != 200 || parseWishBody(t, w)["wish_deleted"] != true {
		t.Fatalf("removing from the last list = %d %s, want 200 and a deleted wish", w.Code, w.Body.String())
	}
	if stored, err := database.GetWishByWishID(f.wish.ID); err != nil || stored != nil {
		t.Errorf("wish after removal from its last list = (%v, %v), want it deleted", stored, err)
	}
}

func TestDeleteWishEverywhereNeedsEveryList(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	req := wishTestReq{handler: DeleteWish, method: "DELETE", params: gin.Params{{Key: "wish_id", Value: f.wish.ID.String()}}}

	w := wishTestSend(t, req, authHeader(t, f.collaborator.ID, false))
	if w.Code != 400 || parseWishBody(t, w)["error"] != "This wish is also on wishlists you can't change. Remove it from this wishlist instead." {
		t.Errorf("collaborator delete = %d %s, want 400", w.Code, w.Body.String())
	}

	// A wishlist the wish isn't on can't be used to read another list.
	other := createTestWishlist(t, f.owner.ID)
	notOn := req
	notOn.path = "/api/wishes/" + f.wish.ID.String() + "?wishlist=" + other.ID.String()
	if w := wishTestSend(t, notOn, authHeader(t, f.owner.ID, false)); w.Code != 400 {
		t.Errorf("delete answering for a list the wish isn't on = %d, want 400", w.Code)
	}

	onB := req
	onB.path = "/api/wishes/" + f.wish.ID.String() + "?wishlist=" + f.listB.ID.String()
	if w := wishTestSend(t, onB, authHeader(t, f.owner.ID, false)); w.Code != 201 {
		t.Fatalf("owner delete = %d %s, want 201", w.Code, w.Body.String())
	}
	for _, list := range []models.Wishlist{f.listA, f.listB} {
		if wishes := wishesOnList(t, list.ID, f.owner.ID); len(wishes) != 0 {
			t.Errorf("list %s = %v, want it empty", list.ID, wishes)
		}
	}
}

func TestAPIUpdateWishOnASharedWish(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	update := func(userID, wishlistID uuid.UUID, body string) *httptest.ResponseRecorder {
		return wishTestSend(t, wishTestReq{handler: APIUpdateWish, method: "POST", path: "/api/wishes/" + f.wish.ID.String() + "?wishlist=" + wishlistID.String(), body: body, params: gin.Params{{Key: "wish_id", Value: f.wish.ID.String()}}}, authHeader(t, userID, false))
	}

	// The collaborator on list A may set its category there, but not change
	// what list B shows too.
	if w := update(f.collaborator.ID, f.listA.ID, fmt.Sprintf(`{"name":"Renamed wish"}`)); w.Code != 400 || parseWishBody(t, w)["error"] != "This wish is also on wishlists you can't change, so only its category can be changed here." {
		t.Errorf("collaborator rename = %d %s, want 400", w.Code, w.Body.String())
	}
	w := update(f.collaborator.ID, f.listA.ID, fmt.Sprintf(`{"name":%q,"category_name":"Books"}`, f.wish.Name))
	if w.Code != 201 {
		t.Fatalf("collaborator category change = %d %s, want 201", w.Code, w.Body.String())
	}
	if onA, _ := database.GetWishOnWishlist(f.wish.ID, f.listA.ID); onA == nil || onA.CategoryID == nil {
		t.Errorf("wish on list A = %+v, want a category", onA)
	}
	if onB, _ := database.GetWishOnWishlist(f.wish.ID, f.listB.ID); onB == nil || onB.CategoryID != nil {
		t.Errorf("wish on list B = %+v, want no category", onB)
	}
	if w := update(f.collaborator.ID, f.listB.ID, fmt.Sprintf(`{"name":%q}`, f.wish.Name)); w.Code != 400 {
		t.Errorf("collaborator updating through list B = %d, want 400", w.Code)
	}

	// A new name must be free on every list the wish is on.
	taken := createTestWish(t, f.owner.ID, f.listB.ID)
	if w := update(f.owner.ID, f.listA.ID, fmt.Sprintf(`{"name":%q}`, taken.Name)); w.Code != 400 || parseWishBody(t, w)["error"] != "There is already a wish with that name in this wishlist." {
		t.Errorf("rename onto a name on list B = %d %s, want 400", w.Code, w.Body.String())
	}
	if w := update(f.owner.ID, f.listA.ID, `{"name":"Renamed shared wish"}`); w.Code != 201 {
		t.Fatalf("owner rename = %d %s, want 201", w.Code, w.Body.String())
	}
	if onB, _ := database.GetWishOnWishlist(f.wish.ID, f.listB.ID); onB == nil || onB.Name != "Renamed shared wish" {
		t.Errorf("wish on list B = %+v, want the new name", onB)
	}
}

func TestClaimOnASharedWish(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	claim := func(userID, wishlistID uuid.UUID) *httptest.ResponseRecorder {
		return wishTestSend(t, wishTestReq{handler: RegisterWishClaim, method: "POST", body: `{"wishlist_id":"` + wishlistID.String() + `"}`, params: gin.Params{{Key: "wish_id", Value: f.wish.ID.String()}}}, authHeader(t, userID, false))
	}

	// A member of list A's group can't claim through list B.
	if w := claim(f.memberA.ID, f.listB.ID); w.Code != 400 {
		t.Errorf("claim through a list the member can't see = %d, want 400", w.Code)
	}
	if w := claim(f.memberA.ID, f.listA.ID); w.Code != 201 {
		t.Fatalf("claim = %d %s, want 201", w.Code, w.Body.String())
	}

	// The claim holds on list B too, but list B's viewers don't share list A
	// with the claimer, so they aren't told who it is.
	shown := wishesOnList(t, f.listB.ID, f.memberB.ID)[0].(map[string]interface{})
	claims := shown["wishclaim"].([]interface{})
	if len(claims) != 1 {
		t.Fatalf("claims on list B = %v, want one", claims)
	}
	if user := claims[0].(map[string]interface{})["user"].(map[string]interface{}); user["first_name"] != "Hidden" || user["id"] != uuid.Nil.String() {
		t.Errorf("claimer shown on list B = %v, want a hidden user", user)
	}
	if w := claim(f.memberB.ID, f.listB.ID); w.Code != 400 || parseWishBody(t, w)["error"] != "Wish is already claimed." {
		t.Errorf("second claim through list B = %d %s, want 400", w.Code, w.Body.String())
	}

	// On list A, which the claimer can see, they are named.
	user := wishesOnList(t, f.listA.ID, f.memberA.ID)[0].(map[string]interface{})["wishclaim"].([]interface{})[0].(map[string]interface{})["user"].(map[string]interface{})
	if user["id"] != f.memberA.ID.String() || user["first_name"] == "Hidden" {
		t.Errorf("claimer shown on list A = %v, want the claimer", user)
	}
}

func TestCollaboratorOnAnyListCannotClaimASharedWish(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	group := createTestGroup(t, f.owner.ID)
	addGroupMembership(t, group.ID, f.collaborator.ID)
	addWishlistMembership(t, f.listB.ID, group.ID)

	w := wishTestSend(t, wishTestReq{handler: RegisterWishClaim, method: "POST", body: `{"wishlist_id":"` + f.listB.ID.String() + `"}`, params: gin.Params{{Key: "wish_id", Value: f.wish.ID.String()}}}, authHeader(t, f.collaborator.ID, false))
	if w.Code != 400 || parseWishBody(t, w)["error"] != "You cannot claim wishes on wishlists where you are a collaborator." {
		t.Errorf("collaborator claim through list B = %d %s, want 400", w.Code, w.Body.String())
	}
}

// A claimer is told when a wish leaves the last list they could see it on,
// and not while it is still on one.
func TestNotifyDeletedWishClaimersOnlyTellsClaimersWhoLostTheWish(t *testing.T) {
	setupControllersDB(t)
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	f := sharedWishSetup(t)
	wishTestSeedClaim(t, f.wish.ID, f.memberA.ID)

	notifyDeletedWishClaimers(f.wish, []models.Wishlist{f.listB}, []models.Wishlist{f.listA}, claimersOf(t, f.wish.ID))
	if got := srv.messageCount(); got != 0 {
		t.Errorf("removal from a list the claimer can't see sent %d e-mails, want none", got)
	}
	notifyDeletedWishClaimers(f.wish, []models.Wishlist{f.listA}, []models.Wishlist{f.listB}, claimersOf(t, f.wish.ID))
	if got := srv.messageCount(); got != 1 {
		t.Errorf("removal from the claimer's only list sent %d e-mails, want one", got)
	}
}

// joinClaimForTest puts a user on the live claim of a wish, as joining a
// shared claim will.
func joinClaimForTest(t *testing.T, wishID, userID uuid.UUID) {
	t.Helper()
	claims, err := database.GetWishClaimFromWish(wishID)
	if err != nil || len(claims) != 1 {
		t.Fatalf("claims = (%v, %v), want one to join", claims, err)
	}
	participant := models.WishClaimParticipant{ClaimID: claims[0].ID, UserID: userID}
	participant.ID = uuid.New()
	participant.CreatedAt = time.Now().Add(time.Minute)
	if err := database.Instance.Create(&participant).Error; err != nil {
		t.Fatalf("failed to join the claim: %v", err)
	}
}

// Each person on a claim is named only on the lists they can see: someone
// who sees only list A is hidden from list B's viewers, and the other way
// round.
func TestClaimParticipantsAreMaskedEachOnTheirOwn(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	wishTestSeedClaim(t, f.wish.ID, f.memberA.ID)
	joinClaimForTest(t, f.wish.ID, f.memberB.ID)

	shownTo := func(wishlistID, viewerID uuid.UUID) []map[string]interface{} {
		t.Helper()
		claims := wishesOnList(t, wishlistID, viewerID)[0].(map[string]interface{})["wishclaim"].([]interface{})
		if len(claims) != 1 {
			t.Fatalf("claims = %v, want one", claims)
		}
		people := []map[string]interface{}{}
		for _, person := range claims[0].(map[string]interface{})["participants"].([]interface{}) {
			people = append(people, person.(map[string]interface{}))
		}
		return people
	}
	named := func(person map[string]interface{}, user models.User) bool {
		return person["id"] == user.ID.String() && person["first_name"] == user.FirstName
	}
	hidden := func(person map[string]interface{}) bool {
		return person["id"] == uuid.Nil.String() && person["first_name"] == "Hidden"
	}

	if onA := shownTo(f.listA.ID, f.memberA.ID); len(onA) != 2 || !named(onA[0], f.memberA) || !hidden(onA[1]) {
		t.Errorf("participants on list A = %v, want member A named and member B hidden", onA)
	}
	if onB := shownTo(f.listB.ID, f.memberB.ID); len(onB) != 2 || !hidden(onB[0]) || !named(onB[1], f.memberB) {
		t.Errorf("participants on list B = %v, want member A hidden and member B named", onB)
	}
}

// Everyone on a claim of a deleted wish is told, each about a list they can
// see.
func TestNotifyDeletedWishClaimersTellsEveryParticipant(t *testing.T) {
	setupControllersDB(t)
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	f := sharedWishSetup(t)
	wishTestSeedClaim(t, f.wish.ID, f.memberA.ID)
	joinClaimForTest(t, f.wish.ID, f.memberB.ID)

	notifyDeletedWishClaimers(f.wish, []models.Wishlist{f.listA, f.listB}, nil, claimersOf(t, f.wish.ID))
	if got := srv.messageCount(); got != 2 {
		t.Errorf("deleting a wish two people claimed sent %d e-mails, want two", got)
	}
}

func TestWishPlacementHandlers_InjectedFailures(t *testing.T) {
	addFixture := func(t *testing.T) wishTestReq {
		f := sharedWishSetup(t)
		listC := createTestWishlist(t, f.owner.ID)
		return wishTestReq{handler: AddWishToWishlist, method: "POST", params: wishPlacementParams(f.wish.ID, listC.ID), userID: f.owner.ID}
	}
	removeFixture := func(t *testing.T) wishTestReq {
		f := sharedWishSetup(t)
		return wishTestReq{handler: RemoveWishFromWishlist, method: "DELETE", params: wishPlacementParams(f.wish.ID, f.listB.ID), userID: f.owner.ID}
	}
	removeLastFixture := func(t *testing.T) wishTestReq {
		owner := createTestUser(t)
		wishlist := createTestWishlist(t, owner.ID)
		wish := createTestWish(t, owner.ID, wishlist.ID)
		return wishTestReq{handler: RemoveWishFromWishlist, method: "DELETE", params: wishPlacementParams(wish.ID, wishlist.ID), userID: owner.ID}
	}
	optionsFixture := func(t *testing.T) wishTestReq {
		f := sharedWishSetup(t)
		return wishTestReq{handler: GetWishPlacementOptions, method: "GET", params: gin.Params{{Key: "wish_id", Value: f.wish.ID.String()}}, userID: f.owner.ID}
	}
	wishTestRunFailures(t, []wishTestFailCase{
		{name: "add: wish lookup", fixture: addFixture, op: "query", table: "wishes", want: 500, wantErr: "Failed to get wish."},
		{name: "add: wishlists lookup", fixture: addFixture, op: "query", table: "wishlists", want: 500, wantErr: "Failed to get the wishlists of the wish."},
		{name: "add: access check", fixture: addFixture, op: "query", table: "wishlists", skip: 1, want: 500, wantErr: "Failed to verify wishlist access."},
		// After the ownership checks of the wish's two lists.
		{name: "add: target access check", fixture: addFixture, op: "query", table: "wishlists", skip: 3, want: 500, wantErr: "Failed to verify wishlist access."},
		{name: "add: target lookup", fixture: addFixture, op: "query", table: "wishlists", skip: 4, want: 500, wantErr: "Failed to get wishlist."},
		{name: "add: unique name check", fixture: addFixture, op: "query", table: "wishes", skip: 1, want: 500, wantErr: "Failed to verify wish name."},
		{name: "add: placement", fixture: addFixture, op: "create", table: "wishlist_wishes", want: 500, wantErr: "Failed to add wish to wishlist."},
		{name: "add: wish owner's access check", fixture: addFixture, op: "query", table: "wishlists", skip: 5, want: 500, wantErr: "Failed to verify wishlist access."},
		{name: "add: options", fixture: addFixture, op: "query", table: "wishlists", skip: 6, want: 500, wantErr: "Failed to get the wishlists for the wish."},

		{name: "remove: access check", fixture: removeFixture, op: "query", table: "wishlists", want: 500, wantErr: "Failed to verify wishlist access."},
		{name: "remove: wish lookup", fixture: removeFixture, op: "query", table: "wishlist_wishes", want: 500, wantErr: "Failed to get wish."},
		{name: "remove: wishlists lookup", fixture: removeFixture, op: "query", table: "wishlists", skip: 1, want: 500, wantErr: "Failed to get the wishlists of the wish."},
		{name: "remove: placement", fixture: removeFixture, op: "delete", table: "wishlist_wishes", want: 500, wantErr: "Failed to remove wish from wishlist."},
		{name: "remove: remaining access check", fixture: removeFixture, op: "query", table: "wishlists", skip: 2, want: 500, wantErr: "Failed to verify wishlist access."},
		{name: "remove: options", fixture: removeFixture, op: "query", table: "wishlists", skip: 3, want: 500, wantErr: "Failed to get the wishlists for the wish."},
		{name: "remove last: delete", fixture: removeLastFixture, op: "query", table: "wishlist_wishes", skip: 1, want: 500, wantErr: "Failed to delete wish."},

		{name: "options: wishlists lookup", fixture: optionsFixture, op: "query", table: "wishlists", want: 500, wantErr: "Failed to get the wishlists of the wish."},
		{name: "options: access check", fixture: optionsFixture, op: "query", table: "wishlists", skip: 1, want: 500, wantErr: "Failed to verify wishlist access."},
		{name: "options: owner's lists", fixture: optionsFixture, op: "query", table: "wishlists", skip: 3, want: 500, wantErr: "Failed to get the wishlists for the wish."},
	})
}

// --- Creating a wish on several wishlists ---

func registerWishOn(t *testing.T, userID, wishlistID uuid.UUID, body string) *httptest.ResponseRecorder {
	t.Helper()
	return wishTestSend(t, wishTestReq{handler: RegisterWish, method: "POST", path: "/api/wishes?wishlist=" + wishlistID.String(), body: body}, authHeader(t, userID, false))
}

func TestRegisterWishAlsoOnOtherWishlists(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	listC := createTestWishlist(t, f.owner.ID)

	// The wishlist it is created on, and a repeat, are ignored.
	body := fmt.Sprintf(`{"name":"Created on three","also_wishlist_ids":[%q,%q,%q,%q]}`, f.listB.ID, listC.ID, f.listA.ID, listC.ID)
	w := registerWishOn(t, f.owner.ID, f.listA.ID, body)
	if w.Code != 201 {
		t.Fatalf("status = %d, want 201; body=%s", w.Code, w.Body.String())
	}
	created := parseWishBody(t, w)["wishes"].([]interface{})
	var wishID uuid.UUID
	for _, wish := range created {
		if wish.(map[string]interface{})["name"] == "Created on three" {
			wishID = uuid.MustParse(wish.(map[string]interface{})["id"].(string))
		}
	}
	if wishlists := wishlistsOfWish(t, wishID); len(wishlists) != 3 {
		t.Errorf("new wish is on %d lists, want 3", len(wishlists))
	}
}

func TestRegisterWishAlsoOnOtherWishlistsRefuses(t *testing.T) {
	cases := []struct {
		name    string
		user    func(f sharedWishFixture) uuid.UUID
		also    func(t *testing.T, f sharedWishFixture) string
		wantErr string
	}{
		{
			name:    "nil wishlist",
			user:    func(f sharedWishFixture) uuid.UUID { return f.owner.ID },
			also:    func(*testing.T, sharedWishFixture) string { return uuid.Nil.String() },
			wantErr: "Failed to parse request.",
		},
		{
			name:    "a list the collaborator can't change",
			user:    func(f sharedWishFixture) uuid.UUID { return f.collaborator.ID },
			also:    func(_ *testing.T, f sharedWishFixture) string { return f.listB.ID.String() },
			wantErr: "You are not an owner or collaborator of that wishlist.",
		},
		{
			name: "a name already on the other list",
			user: func(f sharedWishFixture) uuid.UUID { return f.owner.ID },
			also: func(t *testing.T, f sharedWishFixture) string {
				listC := createTestWishlist(t, f.owner.ID)
				clash := createTestWish(t, f.owner.ID, listC.ID)
				clash.Name = "Refused new wish"
				if _, err := database.UpdateWishInDB(clash); err != nil {
					t.Fatalf("failed to rename wish: %v", err)
				}
				return listC.ID.String()
			},
			wantErr: "There is already a wish with that name in that wishlist.",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			f := sharedWishSetup(t)
			w := registerWishOn(t, c.user(f), f.listA.ID, fmt.Sprintf(`{"name":"Refused new wish","also_wishlist_ids":[%q]}`, c.also(t, f)))
			if w.Code != 400 || parseWishBody(t, w)["error"] != c.wantErr {
				t.Fatalf("status = %d %s, want 400 %q", w.Code, w.Body.String(), c.wantErr)
			}
			if unique, err := database.VerifyUniqueWishNameInWishlist("Refused new wish", f.listA.ID); err != nil || !unique {
				t.Errorf("a refused create left a wish behind (unique=%v, err=%v)", unique, err)
			}
		})
	}
}

func TestGetNewWishPlacementOptions(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	send := func(userID uuid.UUID) *httptest.ResponseRecorder {
		return wishTestSend(t, wishTestReq{handler: GetNewWishPlacementOptions, method: "GET", params: gin.Params{{Key: "wishlist_id", Value: f.listA.ID.String()}}}, authHeader(t, userID, false))
	}

	w := send(f.owner.ID)
	if w.Code != 200 {
		t.Fatalf("owner status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	if options := parseWishBody(t, w)["wishlists"].([]interface{}); len(options) != 2 {
		t.Errorf("owner's options = %v, want both of the owner's lists", options)
	}

	w = send(f.collaborator.ID)
	if options := parseWishBody(t, w)["wishlists"].([]interface{}); w.Code != 200 || len(options) != 1 || options[0].(map[string]interface{})["id"] != f.listA.ID.String() {
		t.Errorf("collaborator's options = %d %s, want only list A", w.Code, w.Body.String())
	}

	if w := send(f.memberA.ID); w.Code != 400 {
		t.Errorf("group member status = %d, want 400", w.Code)
	}
}

func TestNewWishOnSeveralWishlists_InjectedFailures(t *testing.T) {
	createFixture := func(t *testing.T) wishTestReq {
		owner := createTestUser(t)
		wishlist := createTestWishlist(t, owner.ID)
		other := createTestWishlist(t, owner.ID)
		return wishTestReq{handler: RegisterWish, method: "POST", path: "/api/wishes?wishlist=" + wishlist.ID.String(), body: fmt.Sprintf(`{"name":"Wish on two lists","also_wishlist_ids":[%q]}`, other.ID), userID: owner.ID}
	}
	optionsFixture := func(t *testing.T) wishTestReq {
		owner := createTestUser(t)
		wishlist := createTestWishlist(t, owner.ID)
		return wishTestReq{handler: GetNewWishPlacementOptions, method: "GET", params: gin.Params{{Key: "wishlist_id", Value: wishlist.ID.String()}}, userID: owner.ID}
	}
	wishTestRunFailures(t, []wishTestFailCase{
		// After the ownership check of the wishlist the wish is created on.
		{name: "create: other list access check", fixture: createFixture, op: "query", table: "wishlists", skip: 1, want: 500, wantErr: "Failed to verify wishlist access."},
		{name: "create: other list name check", fixture: createFixture, op: "query", table: "wishes", skip: 1, want: 500, wantErr: "Failed to verify wish name."},
		{name: "create: placements", fixture: createFixture, op: "create", table: "wishlist_wishes", want: 500, wantErr: "Failed to create wishlist."},

		{name: "options: access check", fixture: optionsFixture, op: "query", table: "wishlists", want: 500, wantErr: "Failed to verify wishlist access."},
		{name: "options: wishlist lookup", fixture: optionsFixture, op: "query", table: "wishlists", skip: 1, want: 500, wantErr: "Failed to get wishlist."},
		{name: "options: owner's lists", fixture: optionsFixture, op: "query", table: "wishlists", skip: 2, want: 500, wantErr: "Failed to get the wishlists for the wish."},
		{name: "options: shared lists", fixture: optionsFixture, op: "query", table: "wishlists", skip: 3, want: 500, wantErr: "Failed to get the wishlists for the wish."},
	})
}

// --- Quantity (#181) ---

// setWishQuantityForTest sets how many of a wish its owner wants.
func setWishQuantityForTest(t *testing.T, wishID uuid.UUID, quantity int) {
	t.Helper()
	if err := database.Instance.Model(&models.Wish{}).Where("wishes.id = ?", wishID).Update("quantity", quantity).Error; err != nil {
		t.Fatalf("failed to set the quantity: %v", err)
	}
}

// claimUnits claims units of a wish through its wishlist.
func claimUnits(t *testing.T, wish models.Wish, wishlist models.Wishlist, userID uuid.UUID, units int) *httptest.ResponseRecorder {
	t.Helper()
	body := fmt.Sprintf(`{"wishlist_id":%q,"quantity":%d}`, wishlist.ID.String(), units)
	return wishTestSend(t, wishTestReq{handler: RegisterWishClaim, method: "POST", body: body, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, userID, false))
}

// changeClaim changes how many units the caller's claim of a wish covers.
func changeClaim(t *testing.T, wish models.Wish, wishlist models.Wishlist, userID uuid.UUID, units int) *httptest.ResponseRecorder {
	t.Helper()
	body := fmt.Sprintf(`{"wishlist_id":%q,"quantity":%d}`, wishlist.ID.String(), units)
	return wishTestSend(t, wishTestReq{handler: UpdateWishClaim, method: "PATCH", body: body, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, userID, false))
}

// secondClaimant adds another member to the group a claimSetup list is in.
func secondClaimant(t *testing.T, wishlist models.Wishlist) models.User {
	t.Helper()
	user := createTestUser(t)
	group := createTestGroup(t, user.ID)
	addGroupMembership(t, group.ID, user.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	return user
}

func TestRegisterWishSetsTheQuantity(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	wishlist := createTestWishlist(t, owner.ID)
	create := func(body string) *httptest.ResponseRecorder {
		return wishTestSend(t, wishTestReq{handler: RegisterWish, method: "POST", path: "/api/wishes?wishlist=" + wishlist.ID.String(), body: body}, authHeader(t, owner.ID, false))
	}

	for _, body := range []string{`{"name":"Set of socks","quantity":0}`, `{"name":"Set of socks","quantity":100}`} {
		if w := create(body); w.Code != 400 || parseWishBody(t, w)["error"] != "The quantity must be a whole number from 1 to 99." {
			t.Errorf("%s = %d %s, want 400 and the quantity error", body, w.Code, w.Body.String())
		}
	}
	if w := create(`{"name":"Set of socks","quantity":3}`); w.Code != 201 {
		t.Fatalf("create = %d %s, want 201", w.Code, w.Body.String())
	}
	if w := create(`{"name":"Headphones"}`); w.Code != 201 {
		t.Fatalf("create without a quantity = %d %s, want 201", w.Code, w.Body.String())
	}

	quantities := map[string]float64{}
	for _, shown := range wishesOnList(t, wishlist.ID, owner.ID) {
		wish := shown.(map[string]interface{})
		quantities[wish["name"].(string)] = wish["quantity"].(float64)
	}
	if quantities["Set of socks"] != 3 || quantities["Headphones"] != 1 {
		t.Errorf("quantities = %v, want 3 socks and 1 pair of headphones", quantities)
	}
}

// Claimers see how many are wanted and claimed; the owner sees only how many
// they want.
func TestWishObjectShowsQuantityAndClaimedUnits(t *testing.T) {
	setupControllersDB(t)
	owner, claimant, wishlist, wish := claimSetup(t)
	setWishQuantityForTest(t, wish.ID, 3)
	if w := claimUnits(t, wish, wishlist, claimant.ID, 2); w.Code != 201 {
		t.Fatalf("claim = %d %s, want 201", w.Code, w.Body.String())
	}
	wish.Quantity = 3

	for _, c := range []struct {
		viewer      models.User
		wantClaimed int
	}{{claimant, 2}, {owner, 0}} {
		wishObject, err := ConvertWishToWishObject(wish, &c.viewer.ID)
		if err != nil {
			t.Fatal(err)
		}
		if wishObject.Quantity != 3 || wishObject.ClaimedQuantity != c.wantClaimed {
			t.Errorf("viewer %s sees quantity %d, claimed %d; want 3 and %d", c.viewer.FirstName, wishObject.Quantity, wishObject.ClaimedQuantity, c.wantClaimed)
		}
	}
}

func TestRegisterWishClaimTakesUnits(t *testing.T) {
	setupControllersDB(t)
	_, claimant, wishlist, wish := claimSetup(t)
	other := secondClaimant(t, wishlist)
	third := secondClaimant(t, wishlist)
	setWishQuantityForTest(t, wish.ID, 3)

	if w := claimUnits(t, wish, wishlist, claimant.ID, 100); w.Code != 400 || parseWishBody(t, w)["error"] != "The quantity must be a whole number from 1 to 99." {
		t.Errorf("claim of 100 = %d %s, want 400 and the quantity error", w.Code, w.Body.String())
	}
	if w := claimUnits(t, wish, wishlist, claimant.ID, 2); w.Code != 201 {
		t.Fatalf("claim of 2 of 3 = %d %s, want 201", w.Code, w.Body.String())
	}
	if w := claimUnits(t, wish, wishlist, other.ID, 2); w.Code != 400 || parseWishBody(t, w)["error"] != "Only 1 of this wish can still be claimed." {
		t.Errorf("claim of 2 with 1 left = %d %s, want 400 naming the 1 left", w.Code, w.Body.String())
	}
	if w := claimUnits(t, wish, wishlist, other.ID, 1); w.Code != 201 {
		t.Fatalf("claim of the last one = %d %s, want 201", w.Code, w.Body.String())
	}
	if w := claimUnits(t, wish, wishlist, third.ID, 1); w.Code != 400 || parseWishBody(t, w)["error"] != "Wish is already claimed." {
		t.Errorf("claim with none left = %d %s, want 400 'Wish is already claimed.'", w.Code, w.Body.String())
	}
}

func TestUpdateWishClaim(t *testing.T) {
	setupControllersDB(t)
	owner, claimant, wishlist, wish := claimSetup(t)
	other := secondClaimant(t, wishlist)
	setWishQuantityForTest(t, wish.ID, 3)
	if w := claimUnits(t, wish, wishlist, claimant.ID, 1); w.Code != 201 {
		t.Fatalf("claim = %d %s, want 201", w.Code, w.Body.String())
	}

	w := changeClaim(t, wish, wishlist, claimant.ID, 3)
	if w.Code != 200 || parseWishBody(t, w)["message"] != "Claim updated." {
		t.Fatalf("raise to 3 = %d %s, want 200", w.Code, w.Body.String())
	}
	if wishes, _ := parseWishBody(t, w)["wishes"].([]interface{}); len(wishes) != 1 || wishes[0].(map[string]interface{})["claimed_quantity"] != float64(3) {
		t.Errorf("wishes after the change = %v, want the wish with 3 claimed", wishes)
	}
	if w := changeClaim(t, wish, wishlist, claimant.ID, 1); w.Code != 200 {
		t.Errorf("lower to 1 = %d %s, want 200", w.Code, w.Body.String())
	}
	if w := claimUnits(t, wish, wishlist, other.ID, 2); w.Code != 201 {
		t.Fatalf("other's claim of 2 = %d %s, want 201", w.Code, w.Body.String())
	}
	if w := changeClaim(t, wish, wishlist, claimant.ID, 2); w.Code != 400 || parseWishBody(t, w)["error"] != "Only 1 of this wish can still be claimed." {
		t.Errorf("raise past what is left = %d %s, want 400 naming the 1 the claim can cover", w.Code, w.Body.String())
	}

	if w := changeClaim(t, wish, wishlist, secondClaimant(t, wishlist).ID, 1); w.Code != 400 || parseWishBody(t, w)["error"] != "You haven't claimed this wish." {
		t.Errorf("change without a claim = %d %s, want 400", w.Code, w.Body.String())
	}
	if w := changeClaim(t, wish, wishlist, owner.ID, 1); w.Code != 400 || parseWishBody(t, w)["error"] != "You cannot claim wishes on your own wishlist." {
		t.Errorf("change by the owner = %d %s, want 400", w.Code, w.Body.String())
	}
	if w := changeClaim(t, wish, wishlist, claimant.ID, 100); w.Code != 400 || parseWishBody(t, w)["error"] != "The quantity must be a whole number from 1 to 99." {
		t.Errorf("change to 100 = %d %s, want 400 and the quantity error", w.Code, w.Body.String())
	}
}

// Someone who joined a claim is told only the organizer changes it.
func TestUpdateWishClaimByAParticipant(t *testing.T) {
	setupControllersDB(t)
	_, claimant, wishlist, wish := claimSetup(t)
	partner := secondClaimant(t, wishlist)
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	joinClaimForTest(t, wish.ID, partner.ID)

	if w := changeClaim(t, wish, wishlist, partner.ID, 1); w.Code != 400 || parseWishBody(t, w)["error"] != "Only the person who organizes this claim can change it." {
		t.Errorf("change by a participant = %d %s, want 400", w.Code, w.Body.String())
	}
}

func TestUpdateWishClaim_InjectedFailures(t *testing.T) {
	fixture := func(t *testing.T) wishTestReq {
		_, claimant, wishlist, wish := claimSetup(t)
		wishTestSeedClaim(t, wish.ID, claimant.ID)
		return wishTestReq{handler: UpdateWishClaim, method: "PATCH", body: `{"wishlist_id":"` + wishlist.ID.String() + `","quantity":1}`, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}, userID: claimant.ID}
	}
	wishTestRunFailures(t, []wishTestFailCase{
		{name: "save", fixture: fixture, op: "update", table: "wish_claims", want: 500, wantErr: "Failed to update claim."},
		{name: "list wishes", fixture: fixture, op: "query", table: "wishes", want: 500, wantErr: "Failed to get wishes from database."},
	})
}

// captureQuantityLowered turns e-mail on and records the wishes
// NotifyWishQuantityLowered is called for.
func captureQuantityLowered(t *testing.T) chan models.Wish {
	t.Helper()
	restoreConfig(t)
	config.ConfigFile.SMTPEnabled = true
	lowered := make(chan models.Wish, 4)
	original := quantityLoweredNotifier
	t.Cleanup(func() { quantityLoweredNotifier = original })
	quantityLoweredNotifier = func(wish models.Wish) { lowered <- wish }
	return lowered
}

// The owner may lower a quantity below what is claimed, and gets the same
// answer as for a wish nobody claimed; the claimers are told instead.
func TestAPIUpdateWishLowersTheQuantity(t *testing.T) {
	setupControllersDB(t)
	lowered := captureQuantityLowered(t)
	owner, claimant, wishlist, claimed := claimSetup(t)
	free := createTestWish(t, owner.ID, wishlist.ID)
	for _, wish := range []models.Wish{claimed, free} {
		setWishQuantityForTest(t, wish.ID, 3)
	}
	if w := claimUnits(t, claimed, wishlist, claimant.ID, 3); w.Code != 201 {
		t.Fatalf("claim = %d %s, want 201", w.Code, w.Body.String())
	}
	update := func(wish models.Wish, quantity int) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"name":%q,"quantity":%d}`, wish.Name, quantity)
		return wishTestSend(t, wishTestReq{handler: APIUpdateWish, method: "POST", path: "/api/wishes/" + wish.ID.String() + "?wishlist=" + wishlist.ID.String(), body: body, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, owner.ID, false))
	}

	if w := update(claimed, 0); w.Code != 400 || parseWishBody(t, w)["error"] != "The quantity must be a whole number from 1 to 99." {
		t.Errorf("update to 0 = %d %s, want 400 and the quantity error", w.Code, w.Body.String())
	}

	answers := []string{}
	for _, wish := range []models.Wish{claimed, free} {
		w := update(wish, 1)
		if w.Code != 201 {
			t.Fatalf("lowering %s = %d %s, want 201", wish.Name, w.Code, w.Body.String())
		}
		body := parseWishBody(t, w)
		answer := body["wish"].(map[string]interface{})
		answers = append(answers, fmt.Sprint(body["message"], answer["quantity"], answer["claimed_quantity"], answer["wishclaim"]))
	}
	if answers[0] != answers[1] {
		t.Errorf("answers differ between a claimed and a free wish: %q / %q", answers[0], answers[1])
	}
	for _, wish := range []models.Wish{claimed, free} {
		select {
		case got := <-lowered:
			if got.Quantity != 1 {
				t.Errorf("notified with quantity %d, want 1", got.Quantity)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no notification for %s", wish.Name)
		}
	}

	// Raising it tells nobody.
	if w := update(free, 2); w.Code != 201 {
		t.Fatalf("raise = %d %s, want 201", w.Code, w.Body.String())
	}
	select {
	case got := <-lowered:
		t.Errorf("raising the quantity notified for %s", got.Name)
	case <-time.After(100 * time.Millisecond):
	}
}

// The quantity shows on every list the wish is on, so a collaborator on only
// one of them can't change it.
func TestAPIUpdateWishQuantityIsShared(t *testing.T) {
	setupControllersDB(t)
	f := sharedWishSetup(t)
	body := fmt.Sprintf(`{"name":%q,"quantity":2}`, f.wish.Name)
	w := wishTestSend(t, wishTestReq{handler: APIUpdateWish, method: "POST", path: "/api/wishes/" + f.wish.ID.String() + "?wishlist=" + f.listA.ID.String(), body: body, params: gin.Params{{Key: "wish_id", Value: f.wish.ID.String()}}}, authHeader(t, f.collaborator.ID, false))
	if w.Code != 400 || parseWishBody(t, w)["error"] != "This wish is also on wishlists you can't change, so only its category can be changed here." {
		t.Errorf("collaborator quantity change = %d %s, want 400", w.Code, w.Body.String())
	}
}

// Only a wish with more claimed than wanted e-mails its claimers.
func TestNotifyOverclaimedWishClaimers(t *testing.T) {
	setupControllersDB(t)
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	_, claimant, wishlist, wish := claimSetup(t)
	setWishQuantityForTest(t, wish.ID, 3)
	if w := claimUnits(t, wish, wishlist, claimant.ID, 2); w.Code != 201 {
		t.Fatalf("claim = %d %s, want 201", w.Code, w.Body.String())
	}

	wish.Quantity = 2
	notifyOverclaimedWishClaimers(wish)
	if got := srv.messageCount(); got != 0 {
		t.Errorf("a wish claimed as much as wanted sent %d e-mails, want none", got)
	}
	wish.Quantity = 1
	notifyOverclaimedWishClaimers(wish)
	if got := srv.messageCount(); got != 1 {
		t.Errorf("an over-claimed wish sent %d e-mails, want one to its claimer", got)
	}
}

func TestNotifyOverclaimedWishClaimersFailuresAreNotFatal(t *testing.T) {
	cases := []struct {
		name  string
		op    string
		table string
		skip  int
	}{
		{name: "claims lookup", op: "query", table: "wish_claims"},
		{name: "wishlists lookup", op: "query", table: "wishlists"},
		{name: "list check", op: "query", table: "wishlists", skip: 1},
		// The claims read looks the participant up first.
		{name: "claimer lookup", op: "query", table: "users", skip: 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			_, claimant, _, wish := claimSetup(t)
			wishTestSeedClaim(t, wish.ID, claimant.ID)
			wish.Quantity = 0
			failDBOperation(t, c.op, c.table, c.skip)
			notifyOverclaimedWishClaimers(wish)
		})
	}
}

// With hidden claimers, others still see how many are claimed, just not by
// whom: the count is what keeps them from buying too many.
func TestHideClaimersStillShowsTheCount(t *testing.T) {
	setupControllersDB(t)
	_, claimant, wishlist, wish := claimSetup(t)
	wishlistTestSave(t, wishlist, func(w *models.Wishlist) { w.HideClaimers = boolPtr(true) })
	other := secondClaimant(t, wishlist)
	setWishQuantityForTest(t, wish.ID, 3)
	if w := claimUnits(t, wish, wishlist, claimant.ID, 2); w.Code != 201 {
		t.Fatalf("claim = %d %s, want 201", w.Code, w.Body.String())
	}

	shown := wishesOnList(t, wishlist.ID, other.ID)[0].(map[string]interface{})
	if shown["quantity"] != float64(3) || shown["claimed_quantity"] != float64(2) {
		t.Errorf("other claimer sees quantity %v, claimed %v; want 3 and 2", shown["quantity"], shown["claimed_quantity"])
	}
	claim := shown["wishclaim"].([]interface{})[0].(map[string]interface{})
	if user := claim["user"].(map[string]interface{}); user["first_name"] != "Hidden" || user["id"] != uuid.Nil.String() {
		t.Errorf("claimer shown = %v, want a hidden user", user)
	}
	if claim["quantity"] != float64(2) {
		t.Errorf("claim quantity = %v, want 2", claim["quantity"])
	}
}

// The pickers show expired wishlists apart, so the options say which are.
func TestWishPlacementOptionsMarkExpiredWishlists(t *testing.T) {
	setupControllersDB(t)
	owner := createTestUser(t)
	past, future := time.Now().Add(-48*time.Hour), time.Now().Add(48*time.Hour)
	live := wishlistTestSave(t, createTestWishlist(t, owner.ID), func(w *models.Wishlist) {
		w.Expires = boolPtr(true)
		w.Date = &future
	})
	expired := wishlistTestSave(t, createTestWishlist(t, owner.ID), func(w *models.Wishlist) {
		w.Expires = boolPtr(true)
		w.Date = &past
	})
	lasting := wishlistTestSave(t, createTestWishlist(t, owner.ID), func(w *models.Wishlist) {
		w.Expires = boolPtr(false)
		w.Date = &past
	})
	wish := createTestWish(t, owner.ID, live.ID)

	w := wishTestSend(t, wishTestReq{handler: GetWishPlacementOptions, method: "GET", params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, owner.ID, false))
	if w.Code != 200 {
		t.Fatalf("status = %d %s, want 200", w.Code, w.Body.String())
	}
	got := map[string]bool{}
	for _, option := range parseWishBody(t, w)["wishlists"].([]interface{}) {
		option := option.(map[string]interface{})
		got[option["id"].(string)] = option["expired"].(bool)
	}
	want := map[string]bool{live.ID.String(): false, expired.ID.String(): true, lasting.ID.String(): false}
	for id, expiredWant := range want {
		if expiredGot, ok := got[id]; !ok || expiredGot != expiredWant {
			t.Errorf("wishlist %s expired = %v (listed %v), want %v", id, expiredGot, ok, expiredWant)
		}
	}
}

// --- Wishes on shared wishlists the wish's owner collaborates on ---

// sharedListFixture is a wisher who keeps a private wishlist and helps with
// a shared one someone else owns. A friend sees the shared list and family
// the private one; neither sees the other list.
type sharedListFixture struct {
	listOwner, wisher, friend, family models.User
	shared, private                   models.Wishlist
	wish                              models.Wish
}

func sharedListSetup(t *testing.T) sharedListFixture {
	t.Helper()
	f := sharedListFixture{listOwner: createTestUser(t), wisher: createTestUser(t), friend: createTestUser(t), family: createTestUser(t)}
	f.shared = makeClaimable(t, createTestWishlist(t, f.listOwner.ID))
	sharedGroup := createTestGroup(t, f.listOwner.ID)
	addGroupMembership(t, sharedGroup.ID, f.friend.ID)
	addWishlistMembership(t, f.shared.ID, sharedGroup.ID)
	addWishCollaborator(t, f.shared.ID, f.wisher.ID)

	f.private = makeClaimable(t, createTestWishlist(t, f.wisher.ID))
	privateGroup := createTestGroup(t, f.wisher.ID)
	addGroupMembership(t, privateGroup.ID, f.family.ID)
	addWishlistMembership(t, f.private.ID, privateGroup.ID)

	f.wish = createTestWish(t, f.wisher.ID, f.private.ID)
	return f
}

func placeWish(t *testing.T, userID, wishID, wishlistID uuid.UUID) *httptest.ResponseRecorder {
	t.Helper()
	return wishTestSend(t, wishTestReq{handler: AddWishToWishlist, method: "POST", params: wishPlacementParams(wishID, wishlistID)}, authHeader(t, userID, false))
}

func unplaceWish(t *testing.T, userID, wishID, wishlistID uuid.UUID) *httptest.ResponseRecorder {
	t.Helper()
	return wishTestSend(t, wishTestReq{handler: RemoveWishFromWishlist, method: "DELETE", params: wishPlacementParams(wishID, wishlistID)}, authHeader(t, userID, false))
}

// shownWish returns the wish as a user sees it on a wishlist, or nil.
func shownWish(t *testing.T, wishlistID, userID, wishID uuid.UUID) map[string]interface{} {
	t.Helper()
	for _, shown := range wishesOnList(t, wishlistID, userID) {
		if wish := shown.(map[string]interface{}); wish["id"] == wishID.String() {
			return wish
		}
	}
	return nil
}

// placementOption returns a wishlist's entry in a picker answer, or nil.
func placementOption(t *testing.T, w *httptest.ResponseRecorder, wishlistID uuid.UUID) map[string]interface{} {
	t.Helper()
	options, _ := parseWishBody(t, w)["wishlists"].([]interface{})
	for _, option := range options {
		if option := option.(map[string]interface{}); option["id"] == wishlistID.String() {
			return option
		}
	}
	return nil
}

// A collaborator can show their own wish on the shared list they help with.
// One claim holds on both lists, its name hidden where the claimer can't see,
// and the shared list's owner manages it there without seeing the claim.
func TestWishOnASharedWishlistItsOwnerCollaboratesOn(t *testing.T) {
	setupControllersDB(t)
	f := sharedListSetup(t)

	// The wisher's picker offers the shared list, saying whose it is.
	options := wishTestSend(t, wishTestReq{handler: GetWishPlacementOptions, method: "GET", params: gin.Params{{Key: "wish_id", Value: f.wish.ID.String()}}}, authHeader(t, f.wisher.ID, false))
	if option := placementOption(t, options, f.shared.ID); option == nil || option["placed"] != false || option["can_edit"] != true || option["owner_id"] != f.listOwner.ID.String() || option["owner_name"] != f.listOwner.FirstName+" "+f.listOwner.LastName {
		t.Fatalf("shared list in the picker = %v, want it offered as the list owner's", option)
	}
	if option := placementOption(t, options, f.private.ID); option == nil || option["placed"] != true || option["owner_id"] != f.wisher.ID.String() {
		t.Errorf("private list in the picker = %v, want it ticked as the wisher's", option)
	}

	if w := placeWish(t, f.wisher.ID, f.wish.ID, f.shared.ID); w.Code != 201 {
		t.Fatalf("putting the wish on the shared list = %d %s, want 201", w.Code, w.Body.String())
	}

	// The list owner sees it on their list, can't change what shows on the
	// wisher's private list too, and can't spread it to their own lists.
	onShared := shownWish(t, f.shared.ID, f.listOwner.ID, f.wish.ID)
	if onShared == nil || onShared["editable_everywhere"] != false {
		t.Fatalf("wish on the shared list for its owner = %v, want it shown, not editable everywhere", onShared)
	}
	rename := `{"name":"Renamed by the list owner"}`
	if w := wishTestSend(t, wishTestReq{handler: APIUpdateWish, method: "POST", path: "/api/wishes/" + f.wish.ID.String() + "?wishlist=" + f.shared.ID.String(), body: rename, params: gin.Params{{Key: "wish_id", Value: f.wish.ID.String()}}}, authHeader(t, f.listOwner.ID, false)); w.Code != 400 {
		t.Errorf("list owner renaming the wish = %d %s, want 400", w.Code, w.Body.String())
	}
	ownersOther := createTestWishlist(t, f.listOwner.ID)
	if w := placeWish(t, f.listOwner.ID, f.wish.ID, ownersOther.ID); w.Code != 400 || parseWishBody(t, w)["error"] != "The wish's owner doesn't own or collaborate on that wishlist." {
		t.Errorf("list owner spreading the wish to their own list = %d %s, want 400", w.Code, w.Body.String())
	}

	// The friend claims it through the shared list; it holds on the private
	// list too, where family can't tell who claimed it.
	if w := claimUnits(t, f.wish, f.shared, f.friend.ID, 1); w.Code != 201 {
		t.Fatalf("friend's claim = %d %s, want 201", w.Code, w.Body.String())
	}
	onPrivate := shownWish(t, f.private.ID, f.family.ID, f.wish.ID)
	claims, _ := onPrivate["wishclaim"].([]interface{})
	if len(claims) != 1 || claims[0].(map[string]interface{})["user"].(map[string]interface{})["first_name"] != "Hidden" {
		t.Errorf("claims family sees = %v, want one hidden claim", claims)
	}
	if w := claimUnits(t, f.wish, f.private, f.family.ID, 1); w.Code != 400 || parseWishBody(t, w)["error"] != "Wish is already claimed." {
		t.Errorf("family claiming it again = %d %s, want 400", w.Code, w.Body.String())
	}

	// Neither the wisher nor the list owner learns about the claim.
	for _, c := range []struct {
		viewer   models.User
		wishlist models.Wishlist
	}{{f.wisher, f.private}, {f.wisher, f.shared}, {f.listOwner, f.shared}} {
		shown := shownWish(t, c.wishlist.ID, c.viewer.ID, f.wish.ID)
		if claims, _ := shown["wishclaim"].([]interface{}); len(claims) != 0 || shown["claimed_quantity"] != float64(0) {
			t.Errorf("a manager sees claims %v (%v claimed)", claims, shown["claimed_quantity"])
		}
	}
}

// Someone who manages one of a wish's lists sees no claims of it on another
// list they only view, and can't claim it there.
func TestManagersOfAnotherListOfTheWishSeeNoClaims(t *testing.T) {
	setupControllersDB(t)

	t.Run("collaborator on one of the owner's lists", func(t *testing.T) {
		f := sharedWishSetup(t)
		wishTestSeedClaim(t, f.wish.ID, f.memberB.ID)
		group := createTestGroup(t, f.owner.ID)
		addGroupMembership(t, group.ID, f.collaborator.ID)
		addWishlistMembership(t, f.listB.ID, group.ID)

		shown := shownWish(t, f.listB.ID, f.collaborator.ID, f.wish.ID)
		if claims, _ := shown["wishclaim"].([]interface{}); len(claims) != 0 || shown["claimed_quantity"] != float64(0) || shown["wish_claimable"] != false {
			t.Errorf("collaborator on list A sees on list B: claims %v, %v claimed, claimable %v; want none and not claimable", claims, shown["claimed_quantity"], shown["wish_claimable"])
		}
		// Someone who manages none of its lists still sees the claim.
		if claims, _ := shownWish(t, f.listB.ID, f.memberB.ID, f.wish.ID)["wishclaim"].([]interface{}); len(claims) != 1 {
			t.Errorf("member of list B sees %d claims, want 1", len(claims))
		}
	})

	t.Run("owner of the shared list viewing the private one", func(t *testing.T) {
		f := sharedListSetup(t)
		if w := placeWish(t, f.wisher.ID, f.wish.ID, f.shared.ID); w.Code != 201 {
			t.Fatalf("placing = %d %s", w.Code, w.Body.String())
		}
		privateGroup := createTestGroup(t, f.wisher.ID)
		addGroupMembership(t, privateGroup.ID, f.listOwner.ID)
		addWishlistMembership(t, f.private.ID, privateGroup.ID)
		if w := claimUnits(t, f.wish, f.private, f.family.ID, 1); w.Code != 201 {
			t.Fatalf("family's claim = %d %s", w.Code, w.Body.String())
		}

		shown := shownWish(t, f.private.ID, f.listOwner.ID, f.wish.ID)
		if claims, _ := shown["wishclaim"].([]interface{}); len(claims) != 0 || shown["wish_claimable"] != false {
			t.Errorf("shared list's owner sees on the private list: claims %v, claimable %v; want none", claims, shown["wish_claimable"])
		}
		if w := claimUnits(t, f.wish, f.private, f.listOwner.ID, 1); w.Code != 400 || parseWishBody(t, w)["error"] != "You cannot claim wishes on your own wishlist." {
			t.Errorf("shared list's owner claiming through the private list = %d %s, want 400", w.Code, w.Body.String())
		}
	})
}

// The scenario of moving a wish: put it on the shared list, then take it off
// the private one. It lives on in the shared list, where both managers may
// now change it, and family, who lost sight of the wish, comes off their
// claim (#205) and is told.
func TestMoveWishToASharedWishlist(t *testing.T) {
	setupControllersDB(t)
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	original := claimsReleasedNotifier
	t.Cleanup(func() { claimsReleasedNotifier = original })
	notified := make(chan []uuid.UUID, 1)
	claimsReleasedNotifier = func(wish models.Wish, from []models.Wishlist, remaining []models.Wishlist, lost lostClaims) {
		notifyReleasedWishClaimers(wish, from, remaining, lost)
		notified <- lost.released
	}

	f := sharedListSetup(t)
	if w := claimUnits(t, f.wish, f.private, f.family.ID, 1); w.Code != 201 {
		t.Fatalf("family's claim = %d %s, want 201", w.Code, w.Body.String())
	}
	if w := placeWish(t, f.wisher.ID, f.wish.ID, f.shared.ID); w.Code != 201 {
		t.Fatalf("putting the wish on the shared list = %d %s, want 201", w.Code, w.Body.String())
	}
	w := unplaceWish(t, f.wisher.ID, f.wish.ID, f.private.ID)
	if w.Code != 200 || parseWishBody(t, w)["wish_deleted"] != false {
		t.Fatalf("taking it off the private list = %d %s, want 200 and the wish kept", w.Code, w.Body.String())
	}

	if wishlists := wishlistsOfWish(t, f.wish.ID); len(wishlists) != 1 || wishlists[0].ID != f.shared.ID {
		t.Fatalf("wish is on %v, want only the shared list", wishlists)
	}
	if stored, err := database.GetWishByWishID(f.wish.ID); err != nil || stored == nil || stored.OwnerID != f.wisher.ID || stored.WishlistID != f.shared.ID {
		t.Errorf("stored wish = (%+v, %v), want the wisher's, mirrored onto the shared list", stored, err)
	}
	select {
	case released := <-notified:
		if len(released) != 1 || released[0] != f.family.ID {
			t.Errorf("released %v, want family", released)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no notification for the removal")
	}
	if got := srv.messageCount(); got != 1 {
		t.Errorf("removal sent %d e-mails, want one to family, who lost sight of the wish", got)
	}
	if shownWish(t, f.private.ID, f.family.ID, f.wish.ID) != nil {
		t.Error("family still sees the wish on the private list")
	}

	// The friend sees it unclaimed: family's claim no longer holds it.
	onShared := shownWish(t, f.shared.ID, f.friend.ID, f.wish.ID)
	claims, _ := onShared["wishclaim"].([]interface{})
	if len(claims) != 0 || onShared["claimed_quantity"] != float64(0) {
		t.Errorf("friend sees claims %v (%v claimed), want none", claims, onShared["claimed_quantity"])
	}

	// Only on the shared list now, it can be changed by both its managers.
	for _, manager := range []models.User{f.wisher, f.listOwner} {
		if shown := shownWish(t, f.shared.ID, manager.ID, f.wish.ID); shown == nil || shown["editable_everywhere"] != true {
			t.Errorf("wish for %s on the shared list = %v, want it editable everywhere", manager.FirstName, shown)
		}
	}

	// And the wisher can put it back on their private list.
	if w := placeWish(t, f.wisher.ID, f.wish.ID, f.private.ID); w.Code != 201 {
		t.Errorf("putting it back = %d %s, want 201", w.Code, w.Body.String())
	}
}

// A collaborator creating a wish on the shared list can show it on their own
// list at once; the list's owner can't send it to the collaborator's lists.
func TestNewWishOnASharedWishlistAndYourOwn(t *testing.T) {
	setupControllersDB(t)
	f := sharedListSetup(t)

	options := wishTestSend(t, wishTestReq{handler: GetNewWishPlacementOptions, method: "GET", params: gin.Params{{Key: "wishlist_id", Value: f.shared.ID.String()}}}, authHeader(t, f.wisher.ID, false))
	if option := placementOption(t, options, f.private.ID); option == nil || option["can_edit"] != true {
		t.Errorf("wisher's own list among the options = %v, want it offered", option)
	}
	ownerOptions := wishTestSend(t, wishTestReq{handler: GetNewWishPlacementOptions, method: "GET", params: gin.Params{{Key: "wishlist_id", Value: f.shared.ID.String()}}}, authHeader(t, f.listOwner.ID, false))
	if option := placementOption(t, ownerOptions, f.private.ID); option != nil {
		t.Errorf("list owner is offered the wisher's private list: %v", option)
	}

	create := func(userID uuid.UUID, name string) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"name":%q,"also_wishlist_ids":[%q]}`, name, f.private.ID)
		return wishTestSend(t, wishTestReq{handler: RegisterWish, method: "POST", path: "/api/wishes?wishlist=" + f.shared.ID.String(), body: body}, authHeader(t, userID, false))
	}
	if w := create(f.listOwner.ID, "List owner's wish"); w.Code != 400 || parseWishBody(t, w)["error"] != "You are not an owner or collaborator of that wishlist." {
		t.Errorf("list owner creating onto the private list = %d %s, want 400", w.Code, w.Body.String())
	}
	if w := create(f.wisher.ID, "Wisher's new wish"); w.Code != 201 {
		t.Fatalf("wisher creating on both = %d %s, want 201", w.Code, w.Body.String())
	}
	if shown := shownWish(t, f.private.ID, f.family.ID, wishIDNamed(t, f.shared.ID, f.wisher.ID, "Wisher's new wish")); shown == nil {
		t.Error("the new wish isn't on the private list")
	}
}

// wishIDNamed finds a wish by name on a wishlist as a user sees it.
func wishIDNamed(t *testing.T, wishlistID, userID uuid.UUID, name string) uuid.UUID {
	t.Helper()
	for _, shown := range wishesOnList(t, wishlistID, userID) {
		if wish := shown.(map[string]interface{}); wish["name"] == name {
			return uuid.MustParse(wish["id"].(string))
		}
	}
	t.Fatalf("no wish named %q", name)
	return uuid.Nil
}

// --- Shared claims (#182) ---

// joinClaim joins a claim of a wish through its wishlist.
func joinClaim(t *testing.T, wish models.Wish, wishlist models.Wishlist, userID uuid.UUID, claimID string) *httptest.ResponseRecorder {
	t.Helper()
	body := fmt.Sprintf(`{"wishlist_id":%q,"claim_id":%q}`, wishlist.ID.String(), claimID)
	return wishTestSend(t, wishTestReq{handler: JoinWishClaim, method: "POST", body: body, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, userID, false))
}

// patchClaim sends a raw PATCH body for the caller's claim of a wish.
func patchClaim(t *testing.T, wish models.Wish, userID uuid.UUID, body string) *httptest.ResponseRecorder {
	t.Helper()
	return wishTestSend(t, wishTestReq{handler: UpdateWishClaim, method: "PATCH", body: body, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, userID, false))
}

// onlyClaim returns the one live claim of a wish.
func onlyClaim(t *testing.T, wishID uuid.UUID) models.WishClaimObject {
	t.Helper()
	claims, err := database.GetWishClaimFromWish(wishID)
	if err != nil || len(claims) != 1 {
		t.Fatalf("claims = (%v, %v), want one", claims, err)
	}
	return claims[0]
}

// silenceJoinMail keeps the join e-mail from being sent in the background.
func silenceJoinMail(t *testing.T) {
	t.Helper()
	original := claimJoinedNotifier
	t.Cleanup(func() { claimJoinedNotifier = original })
	claimJoinedNotifier = func(uuid.UUID, uuid.UUID, uuid.UUID) {}
}

func TestJoinWishClaim(t *testing.T) {
	setupControllersDB(t)
	silenceJoinMail(t)
	_, claimant, wishlist, wish := claimSetup(t)
	partner := secondClaimant(t, wishlist)
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	claimID := onlyClaim(t, wish.ID).ID.String()

	if w := joinClaim(t, wish, wishlist, partner.ID, claimID); w.Code != 400 || parseWishBody(t, w)["error"] != "That claim isn't open to others." {
		t.Fatalf("join a closed claim = %d %s, want 400", w.Code, w.Body.String())
	}
	if w := patchClaim(t, wish, claimant.ID, `{"open_to_join":true}`); w.Code != 200 {
		t.Fatalf("open the claim = %d %s, want 200", w.Code, w.Body.String())
	}

	// The only unit is claimed, and joining still works: it shares the unit.
	w := joinClaim(t, wish, wishlist, partner.ID, claimID)
	if w.Code != 201 || parseWishBody(t, w)["message"] != "You joined the claim." {
		t.Fatalf("join = %d %s, want 201", w.Code, w.Body.String())
	}
	shown := parseWishBody(t, w)["wishes"].([]interface{})[0].(map[string]interface{})
	if shown["claimed_quantity"] != float64(1) {
		t.Errorf("claimed_quantity = %v, want 1: joining doesn't add units", shown["claimed_quantity"])
	}
	claim := shown["wishclaim"].([]interface{})[0].(map[string]interface{})
	if claim["open_to_join"] != true || len(claim["participants"].([]interface{})) != 2 {
		t.Errorf("claim = %v, want it open with two participants", claim)
	}

	if w := joinClaim(t, wish, wishlist, partner.ID, claimID); w.Code != 400 || parseWishBody(t, w)["error"] != "You are already on a claim of this wish." {
		t.Errorf("join twice = %d %s, want 400", w.Code, w.Body.String())
	}
	if w := joinClaim(t, wish, wishlist, secondClaimant(t, wishlist).ID, uuid.NewString()); w.Code != 400 || parseWishBody(t, w)["error"] != "Failed to find that claim on this wish." {
		t.Errorf("join an unknown claim = %d %s, want 400", w.Code, w.Body.String())
	}

	// Leaving is what unclaiming is: the partner comes off, the claim stays.
	leave := wishTestSend(t, wishTestReq{handler: RemoveWishClaim, method: "POST", body: `{}`, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, partner.ID, false))
	if leave.Code != 200 {
		t.Fatalf("leave = %d %s, want 200", leave.Code, leave.Body.String())
	}
	if people := onlyClaim(t, wish.ID).Participants; len(people) != 1 || people[0].ID != claimant.ID {
		t.Errorf("participants after leaving = %v, want only the organizer", people)
	}
}

// Whoever couldn't claim the wish can't join a claim of it either.
func TestJoinWishClaimTakesTheRightToClaim(t *testing.T) {
	setupControllersDB(t)
	silenceJoinMail(t)
	f := sharedWishSetup(t)
	wishTestSeedClaim(t, f.wish.ID, f.memberA.ID)
	if err := database.UpdateWishClaim(f.wish.ID, f.memberA.ID, nil, boolPtr(true)); err != nil {
		t.Fatalf("failed to open the claim: %v", err)
	}
	claimID := onlyClaim(t, f.wish.ID).ID.String()
	stranger := createTestUser(t)

	cases := []struct {
		name    string
		user    models.User
		list    models.Wishlist
		wantErr string
	}{
		{"owner", f.owner, f.listA, "You cannot claim wishes on your own wishlist."},
		{"collaborator on a list, joining through another", f.collaborator, f.listB, "You are not a member of, or an owner of this wishlist group."},
		{"stranger", stranger, f.listA, "You are not a member of, or an owner of this wishlist group."},
	}
	for _, c := range cases {
		if w := joinClaim(t, f.wish, c.list, c.user.ID, claimID); w.Code != 400 || parseWishBody(t, w)["error"] != c.wantErr {
			t.Errorf("%s: join = %d %s, want 400 %q", c.name, w.Code, w.Body.String(), c.wantErr)
		}
	}
	// A collaborator who is also in list B's group is still refused.
	groupB := createTestGroup(t, f.owner.ID)
	addGroupMembership(t, groupB.ID, f.collaborator.ID)
	addWishlistMembership(t, f.listB.ID, groupB.ID)
	if w := joinClaim(t, f.wish, f.listB, f.collaborator.ID, claimID); w.Code != 400 || parseWishBody(t, w)["error"] != "You cannot claim wishes on wishlists where you are a collaborator." {
		t.Errorf("collaborator in list B's group: join = %d %s, want 400", w.Code, w.Body.String())
	}

	// Member B sees the wish through list B only, and may join.
	if w := joinClaim(t, f.wish, f.listB, f.memberB.ID, claimID); w.Code != 201 {
		t.Errorf("member B: join = %d %s, want 201", w.Code, w.Body.String())
	}
}

func TestJoinWishClaimNeedsAClaimID(t *testing.T) {
	setupControllersDB(t)
	_, claimant, wishlist, wish := claimSetup(t)
	send := func(body string) *httptest.ResponseRecorder {
		return wishTestSend(t, wishTestReq{handler: JoinWishClaim, method: "POST", body: body, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}}, authHeader(t, claimant.ID, false))
	}
	if w := send(`{"wishlist_id":"` + wishlist.ID.String() + `"}`); w.Code != 400 || parseWishBody(t, w)["error"] != "Choose the claim to join." {
		t.Errorf("join without claim_id = %d %s, want 400", w.Code, w.Body.String())
	}
	if w := send(`{"claim_id":"` + uuid.Nil.String() + `"}`); w.Code != 400 || parseWishBody(t, w)["error"] != "Failed to parse request." {
		t.Errorf("join with a nil claim_id = %d %s, want 400", w.Code, w.Body.String())
	}
}

func TestJoinWishClaim_InjectedFailures(t *testing.T) {
	silenceJoinMail(t)
	fixture := func(t *testing.T) wishTestReq {
		_, claimant, wishlist, wish := claimSetup(t)
		wishTestSeedClaim(t, wish.ID, claimant.ID)
		if err := database.UpdateWishClaim(wish.ID, claimant.ID, nil, boolPtr(true)); err != nil {
			t.Fatalf("failed to open the claim: %v", err)
		}
		partner := secondClaimant(t, wishlist)
		body := fmt.Sprintf(`{"wishlist_id":%q,"claim_id":%q}`, wishlist.ID.String(), onlyClaim(t, wish.ID).ID.String())
		return wishTestReq{handler: JoinWishClaim, method: "POST", body: body, params: gin.Params{{Key: "wish_id", Value: wish.ID.String()}}, userID: partner.ID}
	}
	wishTestRunFailures(t, []wishTestFailCase{
		{name: "join", fixture: fixture, op: "create", table: "wish_claim_participants", want: 500, wantErr: "Failed to join claim."},
	})
}

// A PATCH with only open_to_join leaves the units alone, and an empty one
// is refused rather than resetting the claim to one unit.
func TestUpdateWishClaimOpenToJoin(t *testing.T) {
	setupControllersDB(t)
	_, claimant, wishlist, wish := claimSetup(t)
	partner := secondClaimant(t, wishlist)
	setWishQuantityForTest(t, wish.ID, 3)
	if w := claimUnits(t, wish, wishlist, claimant.ID, 3); w.Code != 201 {
		t.Fatalf("claim = %d %s, want 201", w.Code, w.Body.String())
	}

	if w := patchClaim(t, wish, claimant.ID, `{"open_to_join":true}`); w.Code != 200 {
		t.Fatalf("open = %d %s, want 200", w.Code, w.Body.String())
	}
	if claim := onlyClaim(t, wish.ID); claim.Quantity != 3 || !claim.OpenToJoin {
		t.Errorf("claim = %+v, want 3 units, open", claim)
	}
	if w := patchClaim(t, wish, claimant.ID, `{}`); w.Code != 400 || parseWishBody(t, w)["error"] != "Nothing to change on the claim." {
		t.Errorf("empty change = %d %s, want 400", w.Code, w.Body.String())
	}

	joinClaimForTest(t, wish.ID, partner.ID)
	if w := patchClaim(t, wish, partner.ID, `{"open_to_join":false}`); w.Code != 400 || parseWishBody(t, w)["error"] != "Only the person who organizes this claim can change it." {
		t.Errorf("close by a participant = %d %s, want 400", w.Code, w.Body.String())
	}
	if w := patchClaim(t, wish, claimant.ID, `{"open_to_join":false,"quantity":2}`); w.Code != 200 {
		t.Fatalf("close and lower = %d %s, want 200", w.Code, w.Body.String())
	}
	if claim := onlyClaim(t, wish.ID); claim.Quantity != 2 || claim.OpenToJoin {
		t.Errorf("claim = %+v, want 2 units, closed", claim)
	}
}

// With hidden claimers, people on the same claim still see each other, and
// everyone else sees neither.
func TestHideClaimersShowsCoBuyersToEachOther(t *testing.T) {
	setupControllersDB(t)
	_, claimant, wishlist, wish := claimSetup(t)
	wishlistTestSave(t, wishlist, func(w *models.Wishlist) { w.HideClaimers = boolPtr(true) })
	partner := secondClaimant(t, wishlist)
	other := secondClaimant(t, wishlist)
	setWishQuantityForTest(t, wish.ID, 2)
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	joinClaimForTest(t, wish.ID, partner.ID)
	wishTestSeedClaim(t, wish.ID, other.ID)

	claimsSeenBy := func(viewer models.User) []interface{} {
		return wishesOnList(t, wishlist.ID, viewer.ID)[0].(map[string]interface{})["wishclaim"].([]interface{})
	}
	namesOn := func(claim interface{}) []string {
		names := []string{}
		for _, person := range claim.(map[string]interface{})["participants"].([]interface{}) {
			names = append(names, person.(map[string]interface{})["first_name"].(string))
		}
		return names
	}

	seenByPartner := claimsSeenBy(partner)
	if names := namesOn(seenByPartner[0]); len(names) != 2 || names[0] != claimant.FirstName || names[1] != partner.FirstName {
		t.Errorf("partner sees their own claim as %v, want both named", names)
	}
	if organizer := seenByPartner[0].(map[string]interface{})["user"].(map[string]interface{}); organizer["id"] != claimant.ID.String() {
		t.Errorf("partner sees the organizer as %v, want them named", organizer)
	}
	if names := namesOn(seenByPartner[1]); len(names) != 1 || names[0] != "Hidden" {
		t.Errorf("partner sees the other claim as %v, want it hidden", names)
	}
	if names := namesOn(claimsSeenBy(other)[0]); len(names) != 2 || names[0] != "Hidden" || names[1] != "Hidden" {
		t.Errorf("another claimer sees the shared claim as %v, want both hidden", names)
	}
}

// The organizer is told who joined, unless the joiner can't see the list
// the e-mail names; nobody is told when nobody else organizes it.
func TestNotifyClaimOrganizerOfJoin(t *testing.T) {
	setupControllersDB(t)
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	var named []string
	original := sendJoinedClaimMail
	t.Cleanup(func() { sendJoinedClaimMail = original })
	sendJoinedClaimMail = func(organizer models.User, wish models.WishObject, wishlist models.WishlistUser, joinerName string) error {
		named = append(named, joinerName)
		return original(organizer, wish, wishlist, joinerName)
	}

	f := sharedWishSetup(t)
	wishTestSeedClaim(t, f.wish.ID, f.memberA.ID)
	claim := onlyClaim(t, f.wish.ID)

	// Member B sees only list B; the e-mail names list A to member A.
	joinClaimForTest(t, f.wish.ID, f.memberB.ID)
	notifyClaimOrganizerOfJoin(f.wish.ID, claim.ID, f.memberB.ID)
	if len(named) != 1 || named[0] != "" {
		t.Errorf("joiner who can't see the organizer's list named %q, want nobody", named)
	}

	// Someone in list A's group too is named.
	partner := createTestUser(t)
	groupA := createTestGroup(t, f.owner.ID)
	addGroupMembership(t, groupA.ID, partner.ID)
	addWishlistMembership(t, f.listA.ID, groupA.ID)
	if err := database.LeaveWishClaim(f.wish.ID, f.memberB.ID); err != nil {
		t.Fatalf("failed to leave: %v", err)
	}
	joinClaimForTest(t, f.wish.ID, partner.ID)
	notifyClaimOrganizerOfJoin(f.wish.ID, claim.ID, partner.ID)
	if want := partner.FirstName + " " + partner.LastName; len(named) != 2 || named[1] != want {
		t.Errorf("joiner who sees the organizer's list named %q, want %q", named, want)
	}
	if got := srv.messageCount(); got != 2 {
		t.Errorf("sent %d e-mails, want two", got)
	}

	// Nothing is sent for a claim that's gone, or to an organizer who joined.
	notifyClaimOrganizerOfJoin(f.wish.ID, uuid.New(), partner.ID)
	notifyClaimOrganizerOfJoin(f.wish.ID, claim.ID, f.memberA.ID)
	notifyClaimOrganizerOfJoin(uuid.New(), claim.ID, partner.ID)
	if len(named) != 2 {
		t.Errorf("sent e-mails naming %q, want no more than two", named)
	}
}

func TestNotifyClaimOrganizerOfJoinFailuresAreNotFatal(t *testing.T) {
	cases := []struct {
		name  string
		op    string
		table string
		skip  int
	}{
		{"wish lookup", "query", "wishes", 0},
		{"claims lookup", "query", "wish_claims", 0},
		{"wishlists lookup", "query", "wishlists", 0},
		{"organizer's view check", "query", "wishlists", 1},
		{"joiner's view check", "query", "wishlist_memberships", 1},
		{"organizer lookup", "query", "users", 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			srv := startFakeSMTPServer(t)
			configureTestSMTP(t, srv)
			_, claimant, wishlist, wish := claimSetup(t)
			partner := secondClaimant(t, wishlist)
			wishTestSeedClaim(t, wish.ID, claimant.ID)
			joinClaimForTest(t, wish.ID, partner.ID)
			claimID := onlyClaim(t, wish.ID).ID
			failDBOperation(t, c.op, c.table, c.skip)

			notifyClaimOrganizerOfJoin(wish.ID, claimID, partner.ID)
			if got := srv.messageCount(); got != 0 {
				t.Errorf("sent %d e-mails after a failure, want none", got)
			}
		})
	}
}

// --- Claims of those who lose sight of a wish (#205) ---

// lostSightFixture is a wish on two claimable lists of its owner's, each
// shared with its own group. Member A, in group A only, claimed it and
// member B, in group B only, joined the claim; "both" is in both groups and
// has a claim of their own.
type lostSightFixture struct {
	owner, memberA, memberB, both models.User
	listA, listB                  models.Wishlist
	groupA, groupB                models.Group
	wish                          models.Wish
}

func lostSightSetup(t *testing.T) lostSightFixture {
	t.Helper()
	f := lostSightFixture{owner: createTestUser(t), memberA: createTestUser(t), memberB: createTestUser(t), both: createTestUser(t)}
	f.listA = makeClaimable(t, createTestWishlist(t, f.owner.ID))
	f.listB = makeClaimable(t, createTestWishlist(t, f.owner.ID))
	f.groupA = createTestGroup(t, f.owner.ID)
	f.groupB = createTestGroup(t, f.owner.ID)
	addGroupMembership(t, f.groupA.ID, f.owner.ID)
	addGroupMembership(t, f.groupB.ID, f.owner.ID)
	addGroupMembership(t, f.groupA.ID, f.memberA.ID)
	addGroupMembership(t, f.groupB.ID, f.memberB.ID)
	addGroupMembership(t, f.groupA.ID, f.both.ID)
	addGroupMembership(t, f.groupB.ID, f.both.ID)
	addWishlistMembership(t, f.listA.ID, f.groupA.ID)
	addWishlistMembership(t, f.listB.ID, f.groupB.ID)
	f.wish = createTestWish(t, f.owner.ID, f.listA.ID)
	if err := database.AddWishToWishlist(f.wish.ID, f.listB.ID, nil); err != nil {
		t.Fatalf("failed to put the wish on list B: %v", err)
	}
	setWishQuantityForTest(t, f.wish.ID, 2)
	wishTestSeedClaim(t, f.wish.ID, f.memberA.ID)
	joinClaimForTest(t, f.wish.ID, f.memberB.ID)
	wishTestSeedClaim(t, f.wish.ID, f.both.ID)
	return f
}

// onClaimOfWish lists who is on a live claim of the wish, by first name.
func onClaimOfWish(t *testing.T, wishID uuid.UUID) map[uuid.UUID]bool {
	t.Helper()
	claims, err := database.GetWishClaimFromWish(wishID)
	if err != nil {
		t.Fatalf("failed to read the claims: %v", err)
	}
	on := map[uuid.UUID]bool{}
	for _, claim := range claims {
		for _, participant := range claim.Participants {
			on[participant.ID] = true
		}
	}
	return on
}

func TestReleaseClaimsOfThoseWhoLostSight(t *testing.T) {
	setupControllersDB(t)
	f := lostSightSetup(t)

	if released, err := releaseClaimsOfThoseWhoLostSight(f.wish.ID); err != nil || len(released.released)+len(released.asked) != 0 {
		t.Fatalf("released (%v, %v) while everyone sees the wish, want nobody", released, err)
	}

	// Member A, the organizer, loses sight of the wish; member B takes over.
	if err := database.RemoveWishFromWishlist(f.wish.ID, f.listA.ID); err != nil {
		t.Fatal(err)
	}
	released, err := releaseClaimsOfThoseWhoLostSight(f.wish.ID)
	if err != nil || len(released.released) != 1 || released.released[0] != f.memberA.ID || len(released.asked) != 0 {
		t.Fatalf("released (%v, %v), want member A", released, err)
	}
	if on := onClaimOfWish(t, f.wish.ID); on[f.memberA.ID] || !on[f.memberB.ID] || !on[f.both.ID] {
		t.Errorf("on claims = %v, want member B and both, not member A", on)
	}
	for _, claim := range mustClaims(t, f.wish.ID) {
		if claim.Participants[0].ID == f.memberB.ID && claim.User.ID != f.memberB.ID {
			t.Errorf("claim organizer = %v, want member B to have taken over", claim.User)
		}
	}

	// A deleted wish has no lists: everyone comes off.
	if err := database.Instance.Model(&models.Wish{}).Where("id = ?", f.wish.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if released, err := releaseClaimsOfThoseWhoLostSight(f.wish.ID); err != nil || len(released.released) != 2 {
		t.Errorf("released (%v, %v) from a deleted wish, want both left", released, err)
	}
}

func mustClaims(t *testing.T, wishID uuid.UUID) []models.WishClaimObject {
	t.Helper()
	claims, err := database.GetWishClaimFromWish(wishID)
	if err != nil {
		t.Fatalf("failed to read the claims: %v", err)
	}
	return claims
}

func TestReleaseClaimsOfThoseWhoLostSightFailures(t *testing.T) {
	cases := []struct {
		name  string
		op    string
		table string
		skip  int
	}{
		{"claims", "query", "wish_claims", 0},
		{"wishlists", "query", "wishlists", 0},
		{"manages", "query", "wishlists", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			f := lostSightSetup(t)
			failDBOperation(t, c.op, c.table, c.skip)
			if _, err := releaseClaimsOfThoseWhoLostSight(f.wish.ID); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

// Every change that can take a wish out of a claimer's sight, or make them
// manage it, takes them off their claim; those who still see it stay on.
func TestChangesThatHideAWishReleaseItsClaims(t *testing.T) {
	cases := []struct {
		name     string
		change   func(t *testing.T, f lostSightFixture) (int, string)
		released []string
	}{
		{"wish taken off list A", func(t *testing.T, f lostSightFixture) (int, string) {
			w := unplaceWish(t, f.owner.ID, f.wish.ID, f.listA.ID)
			return w.Code, w.Body.String()
		}, []string{"memberA"}},
		{"list A deleted", func(t *testing.T, f lostSightFixture) (int, string) {
			code, resp := wlDo(DeleteWishlist, "DELETE", "/", "", authHeader(t, f.owner.ID, false), wishlistTestParams(f.listA.ID))
			return code, fmt.Sprint(resp)
		}, []string{"memberA"}},
		{"list B unshared from group B", func(t *testing.T, f lostSightFixture) (int, string) {
			code, resp := wlDo(RemoveFromWishlist, "POST", "/", `{"group_id":"`+f.groupB.ID.String()+`"}`, authHeader(t, f.owner.ID, false), wishlistTestParams(f.listB.ID))
			return code, fmt.Sprint(resp)
		}, []string{"memberB"}},
		{"member A removed from group A", func(t *testing.T, f lostSightFixture) (int, string) {
			w := wishTestSend(t, wishTestReq{handler: RemoveFromGroup, method: "POST", body: `{"member_id":"` + f.memberA.ID.String() + `"}`, params: gin.Params{{Key: "group_id", Value: f.groupA.ID.String()}}}, authHeader(t, f.owner.ID, false))
			return w.Code, w.Body.String()
		}, []string{"memberA"}},
		{"member B leaves group B", func(t *testing.T, f lostSightFixture) (int, string) {
			w := wishTestSend(t, wishTestReq{handler: RemoveSelfFromGroup, method: "POST", params: gin.Params{{Key: "group_id", Value: f.groupB.ID.String()}}}, authHeader(t, f.memberB.ID, false))
			return w.Code, w.Body.String()
		}, []string{"memberB"}},
		{"group A deleted", func(t *testing.T, f lostSightFixture) (int, string) {
			w := wishTestSend(t, wishTestReq{handler: DeleteGroup, method: "DELETE", params: gin.Params{{Key: "group_id", Value: f.groupA.ID.String()}}}, authHeader(t, f.owner.ID, false))
			return w.Code, w.Body.String()
		}, []string{"memberA"}},
		{"member B made a collaborator on list B", func(t *testing.T, f lostSightFixture) (int, string) {
			code, resp := wlDo(APICollaborateWishlist, "POST", "/", `{"users":["`+f.memberB.ID.String()+`"]}`, authHeader(t, f.owner.ID, false), wishlistTestParams(f.listB.ID))
			return code, fmt.Sprint(resp)
		}, []string{"memberB"}},
		{"wish put on a list member A owns", func(t *testing.T, f lostSightFixture) (int, string) {
			theirs := createTestWishlist(t, f.memberA.ID)
			addWishCollaborator(t, theirs.ID, f.owner.ID)
			w := placeWish(t, f.owner.ID, f.wish.ID, theirs.ID)
			return w.Code, w.Body.String()
		}, []string{"memberA"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			silenceReleaseMail(t)
			f := lostSightSetup(t)
			users := map[string]models.User{"memberA": f.memberA, "memberB": f.memberB, "both": f.both}

			if code, body := c.change(t, f); code >= 300 {
				t.Fatalf("change = %d %s, want success", code, body)
			}
			on := onClaimOfWish(t, f.wish.ID)
			for name, user := range users {
				wantOff := false
				for _, released := range c.released {
					wantOff = wantOff || released == name
				}
				if on[user.ID] == wantOff {
					t.Errorf("%s on a claim = %v, want %v", name, on[user.ID], !wantOff)
				}
			}
		})
	}
}

// silenceReleaseMail keeps the released-claim e-mail from being sent.
func silenceReleaseMail(t *testing.T) {
	t.Helper()
	original := claimsReleasedNotifier
	t.Cleanup(func() { claimsReleasedNotifier = original })
	claimsReleasedNotifier = func(models.Wish, []models.Wishlist, []models.Wishlist, lostClaims) {}
}

// Taking a wish off a list e-mails only those whose claims it released.
func TestRemovingAWishTellsOnlyThoseReleased(t *testing.T) {
	setupControllersDB(t)
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	original := claimsReleasedNotifier
	t.Cleanup(func() { claimsReleasedNotifier = original })
	notified := make(chan struct{}, 1)
	claimsReleasedNotifier = func(wish models.Wish, from []models.Wishlist, remaining []models.Wishlist, lost lostClaims) {
		notifyReleasedWishClaimers(wish, from, remaining, lost)
		notified <- struct{}{}
	}
	f := lostSightSetup(t)

	if w := unplaceWish(t, f.owner.ID, f.wish.ID, f.listA.ID); w.Code != 200 {
		t.Fatalf("remove = %d %s, want 200", w.Code, w.Body.String())
	}
	select {
	case <-notified:
	case <-time.After(5 * time.Second):
		t.Fatal("no notification")
	}
	if got := srv.messageCount(); got != 1 {
		t.Errorf("sent %d e-mails, want one to member A", got)
	}

	// Nothing to release, nothing sent.
	NotifyClaimsReleased(f.wish, []models.Wishlist{f.listA}, nil, lostClaims{})
	select {
	case <-notified:
		t.Error("notified with nobody released")
	case <-time.After(100 * time.Millisecond):
	}
}

// A failed release is logged; the removal it follows still succeeds.
func TestReleaseFailuresDontFailTheChange(t *testing.T) {
	setupControllersDB(t)
	silenceReleaseMail(t)
	f := lostSightSetup(t)
	failDBOperation(t, "query", "wish_claim_participants", 0)

	if w := unplaceWish(t, f.owner.ID, f.wish.ID, f.listA.ID); w.Code != 200 {
		t.Fatalf("remove = %d %s, want 200", w.Code, w.Body.String())
	}
	releaseLostClaimsOnWishlists(f.listA.ID)
}

// --- TakeOverWish ---

// takeOverSetup builds owner's claimable wishlist, seen by claimant through a
// group, and a wish former added to it as a collaborator before being
// removed.
func takeOverSetup(t *testing.T) (owner, former, claimant models.User, wishlist models.Wishlist, wish models.Wish) {
	t.Helper()
	owner, claimant, wishlist, _ = claimSetup(t)
	former = createTestUser(t)
	addWishCollaborator(t, wishlist.ID, former.ID)
	wish = createTestWish(t, former.ID, wishlist.ID)
	removeWishCollaborator(t, wishlist.ID, former.ID)
	return
}

func takeOverReq(wishID, wishlistID, userID uuid.UUID) wishTestReq {
	return wishTestReq{
		handler: TakeOverWish,
		method:  "POST",
		params:  gin.Params{{Key: "wish_id", Value: wishID.String()}, {Key: "wishlist_id", Value: wishlistID.String()}},
		userID:  userID,
	}
}

func wishOwner(t *testing.T, wishID uuid.UUID) uuid.UUID {
	t.Helper()
	wish, err := database.GetWishByWishID(wishID)
	if err != nil || wish == nil {
		t.Fatalf("GetWishByWishID = %v, %v", wish, err)
	}
	return wish.OwnerID
}

// A wish only on the owner's lists is simply handed over.
func TestTakeOverWish_HandsOverTheWish(t *testing.T) {
	setupControllersDB(t)
	owner, _, _, wishlist, wish := takeOverSetup(t)

	req := takeOverReq(wish.ID, wishlist.ID, owner.ID)
	w := wishTestSend(t, req, authHeader(t, owner.ID, false))
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	body := parseWishBody(t, w)
	if body["wish_id"] != wish.ID.String() {
		t.Errorf("wish_id = %v, want the same wish %v", body["wish_id"], wish.ID)
	}
	if len(wishTestWishNames(t, body)) != 2 {
		t.Errorf("wishes = %v, want the list's two wishes", body["wishes"])
	}
	stored, err := database.GetWishByWishID(wish.ID)
	if err != nil || stored == nil {
		t.Fatalf("GetWishByWishID = %v, %v", stored, err)
	}
	if stored.OwnerID != owner.ID {
		t.Errorf("owner = %v, want the wishlist's owner %v", stored.OwnerID, owner.ID)
	}
	if !stored.UpdatedAt.Equal(wish.UpdatedAt) {
		t.Errorf("updated_at = %v, want it left at %v so the wish keeps its place", stored.UpdatedAt, wish.UpdatedAt)
	}
}

// The wish is copied rather than handed over whenever its owner still keeps
// it on a list they manage, even one the wishlist's owner may change too.
func TestTakeOverWish_CopiesAWishItsOwnerStillManagesElsewhere(t *testing.T) {
	cases := map[string]func(t *testing.T, owner, former models.User, wish models.Wish) models.Wishlist{
		"the owner collaborates on the former collaborator's list": func(t *testing.T, owner, former models.User, wish models.Wish) models.Wishlist {
			formersList := createTestWishlist(t, former.ID)
			addWishCollaborator(t, formersList.ID, owner.ID)
			return formersList
		},
		"the former collaborator still collaborates on another of the owner's lists": func(t *testing.T, owner, former models.User, wish models.Wish) models.Wishlist {
			ownersOther := createTestWishlist(t, owner.ID)
			addWishCollaborator(t, ownersOther.ID, former.ID)
			return ownersOther
		},
	}
	for name, otherList := range cases {
		t.Run(name, func(t *testing.T) {
			setupControllersDB(t)
			owner, former, _, wishlist, wish := takeOverSetup(t)
			other := otherList(t, owner, former, wish)
			if err := database.AddWishToWishlist(wish.ID, other.ID, nil); err != nil {
				t.Fatalf("AddWishToWishlist: %v", err)
			}

			w := wishTestSend(t, takeOverReq(wish.ID, wishlist.ID, owner.ID), authHeader(t, owner.ID, false))
			if w.Code != 200 {
				t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
			}
			if parseWishBody(t, w)["wish_id"] == wish.ID.String() {
				t.Error("the wish was handed over, want a copy")
			}
			if original, err := database.GetWishOnWishlist(wish.ID, other.ID); err != nil || original == nil || original.OwnerID != former.ID {
				t.Errorf("the original on the other list = %+v (%v), want it still the former collaborator's", original, err)
			}
		})
	}
}

// A wish also on a list the wishlist's owner doesn't manage is split: the
// owner gets a copy on their list, with the image and the claims of those who
// only see it there, and the original stays on the other list.
func TestTakeOverWish_SplitsAWishAlsoOnAnotherList(t *testing.T) {
	setupControllersDB(t)
	imageDir := wishTestImageDir(t)
	owner, former, claimant, wishlist, wish := takeOverSetup(t)
	formersList := createTestWishlist(t, former.ID)
	if err := database.AddWishToWishlist(wish.ID, formersList.ID, nil); err != nil {
		t.Fatalf("AddWishToWishlist: %v", err)
	}
	formersFriend := createTestUser(t)
	group := createTestGroup(t, former.ID)
	addGroupMembership(t, group.ID, formersFriend.ID)
	addWishlistMembership(t, formersList.ID, group.ID)
	if err := database.Instance.Model(&models.Wish{}).Where("id = ?", wish.ID).Update("quantity", 2).Error; err != nil {
		t.Fatalf("failed to set quantity: %v", err)
	}
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	wishTestSeedClaim(t, wish.ID, formersFriend.ID)
	for _, thumbnail := range []bool{false, true} {
		if err := os.MkdirAll(imageDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(imageFilePath(imageDir, wish.ID, thumbnail), []byte("image"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	before, err := database.GetWishByWishID(wish.ID)
	if err != nil || before == nil {
		t.Fatalf("GetWishByWishID = %v, %v", before, err)
	}

	w := wishTestSend(t, takeOverReq(wish.ID, wishlist.ID, owner.ID), authHeader(t, owner.ID, false))
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	splitID, err := uuid.Parse(parseWishBody(t, w)["wish_id"].(string))
	if err != nil || splitID == wish.ID {
		t.Fatalf("wish_id = %v (%v), want a new wish", splitID, err)
	}

	split, err := database.GetWishOnWishlist(splitID, wishlist.ID)
	if err != nil || split == nil || split.OwnerID != owner.ID || split.Name != wish.Name {
		t.Fatalf("copy on the list = %+v (%v), want the owner's copy of %q", split, err, wish.Name)
	}
	if !split.CreatedAt.Equal(before.CreatedAt) || !split.UpdatedAt.Equal(before.UpdatedAt) {
		t.Errorf("copy's dates = %v / %v, want the wish's %v / %v", split.CreatedAt, split.UpdatedAt, before.CreatedAt, before.UpdatedAt)
	}
	if original, err := database.GetWishOnWishlist(wish.ID, wishlist.ID); err != nil || original != nil {
		t.Errorf("the original is still on the list: %v, %v", original, err)
	}
	if original, err := database.GetWishOnWishlist(wish.ID, formersList.ID); err != nil || original == nil || original.OwnerID != former.ID {
		t.Errorf("the original on its other list = %+v (%v), want it still the former collaborator's", original, err)
	}
	if !isOnClaim(t, splitID, claimant.ID) {
		t.Error("the claim of someone who only sees the list didn't move to the copy")
	}
	if !isOnClaim(t, wish.ID, formersFriend.ID) {
		t.Error("the claim of someone who sees the other list left the original")
	}
	for _, thumbnail := range []bool{false, true} {
		if _, err := os.Stat(imageFilePath(imageDir, splitID, thumbnail)); err != nil {
			t.Errorf("copy's image (thumbnail %v): %v", thumbnail, err)
		}
		if _, err := os.Stat(imageFilePath(imageDir, wish.ID, thumbnail)); err != nil {
			t.Errorf("original's image (thumbnail %v): %v", thumbnail, err)
		}
	}
}

// In a shared claim, someone who saw the wish only on the taken-over list
// follows the copy onto a claim of their own, with the same units, and isn't
// told they were released; whoever still sees the original stays on it.
func TestTakeOverWish_SplitsASharedClaim(t *testing.T) {
	setupControllersDB(t)
	srv := startFakeSMTPServer(t)
	configureTestSMTP(t, srv)
	original := claimsReleasedNotifier
	t.Cleanup(func() { claimsReleasedNotifier = original })
	notified := make(chan []uuid.UUID, 1)
	claimsReleasedNotifier = func(wish models.Wish, from []models.Wishlist, remaining []models.Wishlist, lost lostClaims) {
		notified <- lost.released
	}

	owner, former, claimant, wishlist, wish := takeOverSetup(t)
	formersList := createTestWishlist(t, former.ID)
	if err := database.AddWishToWishlist(wish.ID, formersList.ID, nil); err != nil {
		t.Fatalf("AddWishToWishlist: %v", err)
	}
	formersFriend := createTestUser(t)
	group := createTestGroup(t, former.ID)
	addGroupMembership(t, group.ID, formersFriend.ID)
	addWishlistMembership(t, formersList.ID, group.ID)
	if err := database.Instance.Model(&models.Wish{}).Where("id = ?", wish.ID).Update("quantity", 3).Error; err != nil {
		t.Fatalf("failed to set quantity: %v", err)
	}
	// formersFriend organizes an open claim of 2 units, and claimant joins it.
	claim := models.WishClaim{UserID: formersFriend.ID, WishID: wish.ID, Enabled: true, Quantity: 2, OpenToJoin: true}
	claim.ID = uuid.New()
	if _, err := database.CreateWishClaimInDB(claim, nil); err != nil {
		t.Fatalf("CreateWishClaimInDB: %v", err)
	}
	if err := database.JoinWishClaim(wish.ID, claim.ID, claimant.ID, nil); err != nil {
		t.Fatalf("JoinWishClaim: %v", err)
	}

	w := wishTestSend(t, takeOverReq(wish.ID, wishlist.ID, owner.ID), authHeader(t, owner.ID, false))
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	splitID, err := uuid.Parse(parseWishBody(t, w)["wish_id"].(string))
	if err != nil || splitID == wish.ID {
		t.Fatalf("wish_id = %v (%v), want a new wish", splitID, err)
	}

	onCopy, err := database.GetWishClaimFromWish(splitID)
	if err != nil || len(onCopy) != 1 {
		t.Fatalf("claims on the copy = %+v (%v), want one", onCopy, err)
	}
	if c := onCopy[0]; c.Quantity != 2 || !c.OpenToJoin || c.User.ID != claimant.ID || len(c.Participants) != 1 {
		t.Errorf("copy's claim = %+v, want claimant's, open, of 2 units", c)
	}
	onOriginal, err := database.GetWishClaimFromWish(wish.ID)
	if err != nil || len(onOriginal) != 1 {
		t.Fatalf("claims on the original = %+v (%v), want one", onOriginal, err)
	}
	if c := onOriginal[0]; c.ID != claim.ID || c.User.ID != formersFriend.ID || len(c.Participants) != 1 || c.Quantity != 2 {
		t.Errorf("original's claim = %+v, want formersFriend's alone, of 2 units", c)
	}
	select {
	case released := <-notified:
		t.Errorf("released and told: %v, want nobody", released)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestTakeOverWish_Refusals(t *testing.T) {
	cases := []struct {
		name     string
		prepare  func(t *testing.T, owner, former models.User, wishlist models.Wishlist, wish models.Wish) wishTestReq
		wantErr  string
		wantCode int
	}{
		{"not the wishlist's owner", func(t *testing.T, owner, former models.User, wishlist models.Wishlist, wish models.Wish) wishTestReq {
			collaborator := createTestUser(t)
			addWishCollaborator(t, wishlist.ID, collaborator.ID)
			return takeOverReq(wish.ID, wishlist.ID, collaborator.ID)
		}, "Only the wishlist's owner can take over its wishes.", 403},
		{"wish not on the list", func(t *testing.T, owner, former models.User, wishlist models.Wishlist, wish models.Wish) wishTestReq {
			return takeOverReq(uuid.New(), wishlist.ID, owner.ID)
		}, "Failed to find wish on that wishlist.", 400},
		{"already theirs", func(t *testing.T, owner, former models.User, wishlist models.Wishlist, wish models.Wish) wishTestReq {
			own := createTestWish(t, owner.ID, wishlist.ID)
			return takeOverReq(own.ID, wishlist.ID, owner.ID)
		}, "The wish is already yours.", 400},
		{"owner still collaborates", func(t *testing.T, owner, former models.User, wishlist models.Wishlist, wish models.Wish) wishTestReq {
			addWishCollaborator(t, wishlist.ID, former.ID)
			return takeOverReq(wish.ID, wishlist.ID, owner.ID)
		}, "The wish's owner still collaborates on this wishlist.", 400},
		{"bad wish ID", func(t *testing.T, owner, former models.User, wishlist models.Wishlist, wish models.Wish) wishTestReq {
			req := takeOverReq(wish.ID, wishlist.ID, owner.ID)
			req.params[0].Value = "nope"
			return req
		}, "Failed to parse wish ID.", 400},
		{"bad wishlist ID", func(t *testing.T, owner, former models.User, wishlist models.Wishlist, wish models.Wish) wishTestReq {
			req := takeOverReq(wish.ID, wishlist.ID, owner.ID)
			req.params[1].Value = "nope"
			return req
		}, "Failed to parse wishlist ID.", 400},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setupControllersDB(t)
			owner, former, _, wishlist, wish := takeOverSetup(t)
			req := c.prepare(t, owner, former, wishlist, wish)
			w := wishTestSend(t, req, authHeader(t, req.userID, false))
			if w.Code != c.wantCode {
				t.Fatalf("status = %d, want %d; body=%s", w.Code, c.wantCode, w.Body.String())
			}
			if got := parseWishBody(t, w)["error"]; got != c.wantErr {
				t.Errorf("error = %v, want %q", got, c.wantErr)
			}
			if got := wishOwner(t, wish.ID); got != former.ID {
				t.Errorf("the wish changed hands to %v", got)
			}
		})
	}
}

func TestTakeOverWish_BadToken(t *testing.T) {
	setupControllersDB(t)
	owner, _, _, wishlist, wish := takeOverSetup(t)
	w := wishTestSend(t, takeOverReq(wish.ID, wishlist.ID, owner.ID), "Bearer nope")
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
}

func TestTakeOverWish_InjectedFailures(t *testing.T) {
	fixture := func(t *testing.T) wishTestReq {
		owner, _, _, wishlist, wish := takeOverSetup(t)
		return takeOverReq(wish.ID, wishlist.ID, owner.ID)
	}
	wishTestRunFailures(t, []wishTestFailCase{
		{name: "ownership check", fixture: fixture, op: "query", table: "wishlists", want: 500, wantErr: "Failed to verify ownership of wishlist."},
		{name: "wishlist lookup", fixture: fixture, op: "query", table: "wishlists", skip: 1, want: 500, wantErr: "Failed to get wishlist."},
		{name: "wish lookup", fixture: fixture, op: "query", table: "wishlist_wishes", want: 500, wantErr: "Failed to get wish."},
		{name: "collaborator check", fixture: fixture, op: "query", table: "wishlist_collaborators", want: 500, wantErr: "Failed to verify wishlist collaborator status."},
		{name: "whether the wish's owner manages a list of it", fixture: fixture, op: "query", table: "wishlist_wishes", skip: 1, want: 500, wantErr: "Failed to take over the wish."},
		{name: "take over", fixture: fixture, op: "update", table: "wishes", want: 500, wantErr: "Failed to take over the wish."},
		{name: "list wishes", fixture: fixture, op: "query", table: "wishes", skip: 1, want: 500, wantErr: "Failed to get wishes from database."},
	})
}

// A wish the former collaborator also keeps on a list of their own, so it is
// split when taken over.
func takeOverSplitSetup(t *testing.T) wishTestReq {
	t.Helper()
	owner, former, claimant, wishlist, wish := takeOverSetup(t)
	formersList := createTestWishlist(t, former.ID)
	if err := database.AddWishToWishlist(wish.ID, formersList.ID, nil); err != nil {
		t.Fatalf("AddWishToWishlist: %v", err)
	}
	wishTestSeedClaim(t, wish.ID, claimant.ID)
	return takeOverReq(wish.ID, wishlist.ID, owner.ID)
}

// A wish deleted between the handler's checks and the split gets a 400, and
// nothing is copied.
func TestTakeOverWish_SplitWishGoneMeanwhile(t *testing.T) {
	setupControllersDB(t)
	req := takeOverSplitSetup(t)
	wishID := uuid.MustParse(req.params[0].Value)
	header := authHeader(t, req.userID, false)
	var before int64
	if err := database.Instance.Model(&models.Wish{}).Where("owner_id = ?", req.userID).Count(&before).Error; err != nil {
		t.Fatal(err)
	}
	// The split's first update of wishes locks the wish's claims.
	onDBOperation(t, "update", "wishes", 0, func(tx *gorm.DB) {
		if err := tx.Exec("UPDATE wishes SET enabled = ? WHERE id = ?", false, wishID).Error; err != nil {
			t.Errorf("failed to disable the wish: %v", err)
		}
	})

	w := wishTestSend(t, req, header)
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
	if got := parseWishBody(t, w)["error"]; got != "The wish is no longer on this wishlist as it was. Reload the page and try again." {
		t.Errorf("error = %v", got)
	}
	var after int64
	if err := database.Instance.Model(&models.Wish{}).Where("owner_id = ?", req.userID).Count(&after).Error; err != nil || after != before {
		t.Errorf("wishes of the list's owner = %d (%v), want still %d: no copy", after, err, before)
	}
}

// A claim whose people can see neither the original nor the copy's list
// stays on the original, and is released there.
func TestTakeOverWish_ClaimNobodySeesStays(t *testing.T) {
	setupControllersDB(t)
	silenceReleaseMail(t)
	owner, former, _, wishlist, wish := takeOverSetup(t)
	formersList := createTestWishlist(t, former.ID)
	if err := database.AddWishToWishlist(wish.ID, formersList.ID, nil); err != nil {
		t.Fatalf("AddWishToWishlist: %v", err)
	}
	gone := createTestUser(t)
	group := createTestGroup(t, owner.ID)
	membership := addGroupMembership(t, group.ID, gone.ID)
	addWishlistMembership(t, wishlist.ID, group.ID)
	claim := models.WishClaim{UserID: gone.ID, WishID: wish.ID, Enabled: true}
	claim.ID = uuid.New()
	if _, err := database.CreateWishClaimInDB(claim, nil); err != nil {
		t.Fatalf("CreateWishClaimInDB: %v", err)
	}
	if err := database.Instance.Model(&models.GroupMembership{}).Where("id = ?", membership.ID).Update("enabled", false).Error; err != nil {
		t.Fatalf("failed to end the membership: %v", err)
	}

	w := wishTestSend(t, takeOverReq(wish.ID, wishlist.ID, owner.ID), authHeader(t, owner.ID, false))
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var stored models.WishClaim
	if err := database.Instance.Where("id = ?", claim.ID).First(&stored).Error; err != nil {
		t.Fatalf("failed to read the claim: %v", err)
	}
	if stored.WishID != wish.ID || stored.State != models.WishClaimReleased {
		t.Errorf("claim = wish %v, state %q; want released on the original %v", stored.WishID, stored.State, wish.ID)
	}
}

func TestTakeOverWish_SplitFailures(t *testing.T) {
	wishTestRunFailures(t, []wishTestFailCase{
		{name: "wishlists of the wish", fixture: takeOverSplitSetup, op: "query", table: "wishlists", skip: 2, want: 500, wantErr: "Failed to take over the wish."},
		// The first is the handler's check that the wish's owner left the list.
		{name: "edit rights", fixture: takeOverSplitSetup, op: "query", table: "wishlist_collaborators", skip: 1, want: 500, wantErr: "Failed to take over the wish."},
		{name: "claims", fixture: takeOverSplitSetup, op: "query", table: "wish_claims", want: 500, wantErr: "Failed to take over the wish."},
		{name: "claimer's sight", fixture: takeOverSplitSetup, op: "query", table: "wishlist_memberships", want: 500, wantErr: "Failed to take over the wish."},
		{name: "split", fixture: takeOverSplitSetup, op: "create", table: "wishes", want: 500, wantErr: "Failed to take over the wish."},
	})
}

// The copy's image is removed again when the split fails.
func TestTakeOverWish_SplitFailureLeavesNoImage(t *testing.T) {
	setupControllersDB(t)
	imageDir := wishTestImageDir(t)
	req := takeOverSplitSetup(t)
	wishID := uuid.MustParse(req.params[0].Value)
	if err := os.MkdirAll(imageDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imageFilePath(imageDir, wishID, false), []byte("image"), 0644); err != nil {
		t.Fatal(err)
	}
	header := authHeader(t, req.userID, false)
	failDBOperation(t, "create", "wishes", 0)

	if w := wishTestSend(t, req, header); w.Code != 500 {
		t.Fatalf("status = %d, want 500; body=%s", w.Code, w.Body.String())
	}
	entries, err := os.ReadDir(imageDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("image files = %d, want only the original's", len(entries))
	}
}

// A thumbnail that can't be read after the full-size image was copied
// leaves no copied file behind.
func TestCopyWishImage_PartialCopyIsRemoved(t *testing.T) {
	imageDir := wishTestImageDir(t)
	from, to := uuid.New(), uuid.New()
	if err := os.MkdirAll(imageDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imageFilePath(imageDir, from, false), []byte("image"), 0644); err != nil {
		t.Fatal(err)
	}
	// A directory where the thumbnail should be can't be read as a file.
	if err := os.MkdirAll(imageFilePath(imageDir, from, true), 0755); err != nil {
		t.Fatal(err)
	}

	if err := copyWishImage(from, to); err == nil {
		t.Fatal("copyWishImage succeeded with an unreadable thumbnail")
	}
	for _, thumbnail := range []bool{false, true} {
		if _, err := os.Stat(imageFilePath(imageDir, to, thumbnail)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("copied image (thumbnail %v) left behind: %v", thumbnail, err)
		}
	}
}

// A wish taken over, or taken off the list, between the checks and the
// change gets a 400 rather than a 500.
func TestTakeOverWish_WishGoneMeanwhile(t *testing.T) {
	setupControllersDB(t)
	owner, former, _, wishlist, wish := takeOverSetup(t)
	onDBOperation(t, "update", "wishes", 0, func(tx *gorm.DB) {
		if err := tx.Exec("UPDATE wishes SET enabled = ? WHERE id = ?", false, wish.ID).Error; err != nil {
			t.Errorf("failed to disable the wish: %v", err)
		}
	})

	w := wishTestSend(t, takeOverReq(wish.ID, wishlist.ID, owner.ID), authHeader(t, owner.ID, false))
	if w.Code != 400 {
		t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
	if got := parseWishBody(t, w)["error"]; got != "The wish is no longer on this wishlist as it was. Reload the page and try again." {
		t.Errorf("error = %v", got)
	}
	var stored models.Wish
	if err := database.Instance.Where("id = ?", wish.ID).First(&stored).Error; err != nil || stored.OwnerID != former.ID {
		t.Errorf("wish = %+v (%v), want it still the former collaborator's", stored, err)
	}
}

// An image that can't be read stops the split before anything changes.
func TestTakeOverWish_SplitImageCopyFailure(t *testing.T) {
	setupControllersDB(t)
	req := takeOverSplitSetup(t)
	wishID := uuid.MustParse(req.params[0].Value)
	imageDir := wishTestImageDir(t)
	// A directory where the image should be can't be read as a file.
	if err := os.MkdirAll(imageFilePath(imageDir, wishID, false), 0755); err != nil {
		t.Fatal(err)
	}

	w := wishTestSend(t, req, authHeader(t, req.userID, false))
	if w.Code != 500 {
		t.Fatalf("status = %d, want 500; body=%s", w.Code, w.Body.String())
	}
	if original, err := database.GetWishOnWishlist(wishID, uuid.MustParse(req.params[1].Value)); err != nil || original == nil {
		t.Errorf("the wish left the list: %v, %v", original, err)
	}
}

// The API messages with a number filled in can't be looked up by the
// frontend, so the server sends them in the language of the request.
func TestRuntimeMessagesFollowTheRequestLanguage(t *testing.T) {
	newCtx := func(cookie string) (*httptest.ResponseRecorder, *gin.Context) {
		w := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(w)
		ctx.Request = httptest.NewRequest("POST", "/api/auth/wishes", nil)
		if cookie != "" {
			ctx.Request.AddCookie(&http.Cookie{Name: LanguageCookie, Value: cookie})
		}
		return w, ctx
	}
	for _, c := range []struct{ cookie, quantity, units, image string }{
		{"", "The quantity must be a whole number from 1 to 99.", "Only 2 of this wish can still be claimed.", "Image dimensions are too large: at most 24 megapixels."},
		{"en-GB", "THE QUANTITY MUST BE A WHOLE NUMBER FROM 1 TO 99.", "ONLY 2 OF THIS WISH CAN STILL BE CLAIMED.", "IMAGE DIMENSIONS ARE TOO LARGE: AT MOST 24 MEGAPIXELS."},
	} {
		_, ctx := newCtx(c.cookie)
		if got := wishQuantityError(ctx); got != c.quantity {
			t.Errorf("cookie %q: wishQuantityError = %q, want %q", c.cookie, got, c.quantity)
		}
		if got := unitsUnavailableMessage(ctx, &database.UnitsUnavailableError{Available: 2}); got != c.units {
			t.Errorf("cookie %q: unitsUnavailableMessage = %q, want %q", c.cookie, got, c.units)
		}
		w, ctx := newCtx(c.cookie)
		respondImageUploadError(ctx, imageTooLargeError{megapixels: "24"})
		var body map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != 400 || body["error"] != c.image {
			t.Errorf("cookie %q: image refusal = %d %q, want 400 %q", c.cookie, w.Code, w.Body.String(), c.image)
		}
	}
}
