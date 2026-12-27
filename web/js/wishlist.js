function load_page(result) {

    if(result !== false) {
        
        try {

            var login_data = JSON.parse(result);
            
            var email = login_data.data.email
            var first_name = login_data.data.first_name
            var last_name = login_data.data.last_name
            var user_id = login_data.data.id;
            admin = login_data.data.admin;
        } catch {
            var email = ""
            var first_name = ""
            var last_name = ""
            var user_id = 0;
            admin = false;
        }

        showAdminMenu(admin)

    } else {
        var email = ""
        var first_name = ""
        var last_name = ""
    }

    try {
        string_index = document.URL.lastIndexOf('/');
        wishlist_id = document.URL.substring(string_index+1);

        group_id = 0
    }
    catch {
        group_id = 0
        wishlist_id = 0
    }

    var html = `
                ${modalMarkup()}

                <div class="" id="front-page">
                    
                    <div class="module">
                    
                        <div class="wishlist-info" id="wishlist-info-box">

                            <div class="loading-icon-wrapper" id="loading-icon-wrapper-wishlist">
                                <img class="loading-icon" src="/assets/loading.svg">
                            </div>

                            <div id="wishlist-title" class="title">
                            </div>

                            <div class="text-body" id="wishlist-description">
                            </div>

                            <div class="text-body" id="wishlist-info">
                            </div>

                            <div class="wishlist-url-wrapper" id="wishlist-url-wrapper" style="display: none;">
                                <div class="wishlist-url-title" id="wishlist-url-title">
                                </div>
                                <div class="wishlist-url" id="wishlist-url">
                                    <span class="wishlist-url-span" id="wishlist-url-span"></span>
                                    <img id="share-wishlist-url-button" class="share-wishlist-url-button clickable hover" src="/assets/copy.svg" style="" title="${t("Click to copy the URL")}" data-on-click="copyPublicLink">
                                </div>
                            </div>

                            <div class="bottom-right-button" id="" style="">
                                <img class="icon-img  clickable" id="collaborators-wishlist" src="/assets/smile.svg" ${onClick('showWishlistCollaboratorsInWishlist', String(wishlist_id), String(user_id))} title="${t("Wishlist collaborators")}" style="margin: 0.25em;">
                                <img class="icon-img  clickable" id="groups-wishlist" src="/assets/users.svg" ${onClick('showGroupsInWishlist', String(wishlist_id), String(user_id))} title="${t("Wishlist groups")}" style="margin: 0.25em; display: none;">
                                <img class="icon-img  clickable" id="edit-wishlist" src="/assets/edit.svg" ${onClick('editWishlist', String(user_id), String(wishlist_id))} title="${t("Edit wishlist")}" style="margin: 0.25em; display: none;">
                                <button type="button" class="icon-button" id="transfer-wishlist" ${onClick('transferWishlist', String(wishlist_id), String(user_id))} aria-label="${t("Transfer wishlist")}" title="${t("Transfer wishlist")}" style="display: none;"><img class="icon-img" src="/assets/arrow-right.svg" alt=""></button>
                                <img class="icon-img  clickable" id="delete-wishlist" src="/assets/trash-2.svg" ${onClick('deleteWishlist', String(wishlist_id), String(user_id))} title="${t("Delete wishlist")}" style="margin: 0.25em; display: none;">
                            </div>

                        </div>

                    </div>

                    <div class="module">

                        <div id="wishlists-title" class="title">
                            ${t("Wishes:")}
                        </div>

                        <div id="wish-sort-controls" class="wish-sort-controls"></div>

                        <div id="wishes-box" class="wishes">
                            <div class="loading-icon-wrapper" id="loading-icon-wrapper">
                                <img class="loading-icon" src="/assets/loading.svg">
                            </div>
                        </div>

                        <div id="after-occasion" class="after-occasion" hidden>
                            <button type="button" class="button-secondary" ${onClick('openAfterOccasion')}>${t("After the occasion")}</button>
                        </div>

                        <div id="wish-input" class="wish-input">
                            <button id="register-button" ${onClick('createWish', String(wishlist_id), String(user_id), '{{.currency}}')} type="" href="/">${t("Create wish")}</button>
                        </div>

                    </div>

                </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = t("Lists...");
    clearResponse();

    if(result !== false) {
        showLoggedInMenu();
        
        console.log(wishlist_id);
        console.log(group_id);

        get_wishlist(wishlist_id)
        get_categories(wishlist_id);
        get_wishes(wishlist_id, group_id, user_id);
    } else {
        showLoggedOutMenu();
        invalid_session();
    }
}

function get_wishlist(wishlist_id){

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error(t("Could not reach API."));
                return;
            }
            
            if(result.error) {

                error(translateAPIMessage(result.error));

            } else {

                console.log(result);
                placeWishlist(result.wishlist, result.public_url);

            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishlists/" + wishlist_id);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function placeWishlist(wishlist_object, public_url) {

    shownWishlist = wishlist_object;
    showAfterOccasionButton();

    try {
        document.getElementById("loading-icon-wrapper-wishlist").style.display = "none"
    } catch(e) {
        console.log("Error: " + e)
    }

    newWishButton = document.getElementById("register-button")

    document.getElementById("wishlist-title").innerHTML = userText(wishlist_object.name)
    document.getElementById("wishlist-description").innerHTML = userText(wishlist_object.description)
    document.getElementById("wishlist-info").innerHTML = "<br>" + t("By: {name}.", {name: isolate(escapeHTML(wishlist_object.owner.first_name + " " + wishlist_object.owner.last_name))})

    try {
        
        var expiration = new Date(Date.parse(wishlist_object.date));
        expiration_string = GetDateString(expiration)

        if(wishlist_object.expires) {
            document.getElementById("wishlist-info").innerHTML += "<br>" + t("Expires: {date}", {date: expiration_string})
        } else {
            document.getElementById("wishlist-info").innerHTML += "<br>" + t("Does not expire.")
        }

        var box = document.getElementById("wishlist-info-box")

        document.getElementById("wishlist-info-box").innerHTML = box.innerHTML.replace('{wishlist_expiration_date}', wishlist_object.date)
        document.getElementById("wishlist-info-box").innerHTML = box.innerHTML.replace('{wishlist_expires}', wishlist_object.expires)

        if(wishlist_object.claimable) {
            document.getElementById("wishlist-info").innerHTML += "<br>" + t("Wishes are claimable.");
            box = document.getElementById("wishlist-info-box")
            document.getElementById("wishlist-info-box").innerHTML = box.innerHTML.replace('{wishlist_claimable}', "true");
        } else {
            document.getElementById("wishlist-info").innerHTML += "<br>" + t("Wishes are not claimable.");
            box = document.getElementById("wishlist-info-box")
            document.getElementById("wishlist-info-box").innerHTML = box.innerHTML.replace('{wishlist_claimable}', "false");
        }

        if(wishlist_object.public) {
            document.getElementById("wishlist-info").innerHTML += "<br>" + t("Wishlist is public to users without accounts.");
            box = document.getElementById("wishlist-info-box")
            document.getElementById("wishlist-info-box").innerHTML = box.innerHTML.replace('{wishlist_public}', "true");

            document.getElementById("wishlist-url-wrapper").style.display = "flex";
            document.getElementById("wishlist-url-title").innerHTML = t("Public URL:");
            document.getElementById("wishlist-url-span").innerHTML = public_url + "/wishlists/public/" + wishlist_object.public_hash;
        } else {
            document.getElementById("wishlist-info").innerHTML += "<br>" + t("Wishlist is private to shared groups.");
            box = document.getElementById("wishlist-info-box")
            document.getElementById("wishlist-info-box").innerHTML = box.innerHTML.replace('{wishlist_public}', "false");
        }

    } catch(err) {
        console.log("Failed to parse datetime. Error: " + err)
    }

}

// Loads and draws the wishes of a wishlist.
function get_wishes(wishlist_id, group_id, user_id){

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error(t("Could not reach API."));
                return;
            }
            
            if(result.error) {

                error(translateAPIMessage(result.error));

            } else {
                clearResponse();
                wishes = result.wishes;
                //console.log(wishes);

                currency = result.currency;
                currency_padding = result.currency_padding;
                currency_left = result.currency_left;
                // The wish form is only there while its modal is open; it is
                // built with the currency otherwise.
                var priceField = document.getElementById("wish_price");
                if(priceField) {
                    priceField.placeholder = t("Wish price in {currency}", {currency: currency});
                }

                placeWishes(wishes, wishlist_id, user_id);

                var collaborator = false;
                for(var i = 0; i < result.collaborators.length; i++) {
                    if(result.collaborators[i] == user_id) {
                        collaborator = true;
                    }
                }

                if(result.owner_id == user_id || collaborator) {
                    show_owner_inputs();
                }

                // Only the owner can hand the wishlist to someone else.
                if(result.owner_id == user_id) {
                    document.getElementById("transfer-wishlist").style.display = "flex";
                }

            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/wishes?wishlist=" + wishlist_id);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

// Cache of the last rendered wishes and their render arguments, so the sort
// controls can re-render without re-fetching from the API.
var lastWishes = [];
var lastWishlistId = null;
var lastUserId = null;

// Called by the shared sort controls (categoryFunctions.js) after a change.
function rerenderWishes() {
    placeWishes(lastWishes, lastWishlistId, lastUserId);
}

function placeWishes(wishes_array, wishlist_id, user_id) {

    lastWishes = wishes_array;
    lastWishlistId = wishlist_id;
    lastUserId = user_id;
    renderSortControls(wishes_array);
    showAfterOccasionButton();

    var wish_id_array = []

    // Category grouping helpers live in categoryFunctions.js. Each page supplies
    // its own renderer so it can keep its generateWishHtml call signature.
    function renderWishList(list) {
        var listHTML = '';
        for(var j = 0; j < list.length; j++) {
            var function_result = generateWishHtml(list[j], wishlist_id, user_id);
            listHTML += function_result[0];
            if(function_result[1]) {
                wish_id_array.push(list[j].id);
            }
        }
        return listHTML;
    }

    var html = placeWishesGrouped(wishes_array, renderWishList);

    if(wishes_array.length == 0) {
        info(t("Looks like this wishlist is empty..."));

        try {
            document.getElementById("loading-icon-wrapper").style.display = "none"
        } catch(e) {
            console.log("Error: " + e)
        }
    }

    wishlist_object = document.getElementById("wishes-box")
    wishlist_object.innerHTML = html

    if(wish_id_array.length > 0) {
        for(var i = 0; i < wish_id_array.length; i++) {
            GetWishImageThumbail(wish_id_array[i])
        }
    }

}

function generateWishHtml(wish_object, wishlist_id, user_id) {

    var html = '';
    var wish_with_image = false;

    var wishlist_ownerID = wish_object.wishlist_owner.id

    var collaborator = false;
    for(var i = 0; i < wish_object.collaborators.length; i++) {
        if(wish_object.collaborators[i].user.id == user_id) {
            collaborator = true;
            break;
        }
    }

    var wishUpdatedAt = new Date(Date.parse(wish_object.updated_at));
    var wishUpdatedAtString = GetDateString(wishUpdatedAt);

    // Whoever may change the wish never sees its claims, so for them the
    // claimed count is always 0.
    var manages = collaborator || user_id == wishlist_ownerID;
    var quantity = wish_object.quantity ? wish_object.quantity : 1;
    var claimedQuantity = wish_object.claimed_quantity ? wish_object.claimed_quantity : 0;

    if(claimedQuantity >= quantity && !manages && wish_object.wish_claimable) {
        var transparent = " transparent"
    } else {
        var transparent = ""
    }

    html += '<div class="wish-wrapper ' + transparent + '" id="wish_wrapper_' + wish_object.id + '">'

    html += '<div class="wish" id="wish_' + wish_object.id + '">'

    html += `
        <div class="unselectable wish-updatedat" title="${t("Updated at")}">
            <div class="wish-updatedat-date">
                ${wishUpdatedAtString}
            </div>
        </div>
    `;
    
    html += '<div class="wish-title">'
    html += '<div class="profile-icon">'
    html += '<img class="icon-img " src="/assets/gift.svg">'
    html += '</div>'

    html += '<span class="wish-title-text">' + userText(wish_object.name) + '</span>'

    var price = formatPrice(wish_object.price);
    if(price) {
        html += '<div class="wish-price unselectable" title="' + t("Price") + '">' + price + '</div>'
    }

    html += wishQuantityTagHTML(quantity, claimedQuantity, manages, wish_object.wish_claimable)

    html += '</div>'

    html += '<div class="profile">'

    if(wish_object.note !== "" || wish_object.image) {
        html += `<div class="profile-icon clickable" ${onClick('toggle_wish', String(wish_object.id))} title="${t("Expandable")}">`;

        if(wish_object.image) {
            html += '<img id="wish_' + wish_object.id + '_arrow" class="icon-img " src="/assets/chevron-down.svg">'
        } else {
            html += '<img id="wish_' + wish_object.id + '_arrow" class="icon-img " src="/assets/chevron-right.svg">'
        }

        html += '</div>'
    }

    if(wish_object.url !== "") {
        html += `<div class="profile-icon clickable" ${onClick('openURLModal', wish_object.url)} title="${t("Go to webpage")}">`
        html += '<img class="icon-img " src="/assets/link.svg">'
        html += '</div>'
    }

    if(collaborator || user_id == wishlist_ownerID) {
        // A wish added by someone who no longer collaborates on the list,
        // and so no longer manages it here, can be taken over by the list's
        // owner. Only the owner and the collaborators can put a wish on a
        // list, so a wish here that is neither the owner's nor a current
        // collaborator's was added by someone since removed.
        if(user_id == wishlist_ownerID && wish_object.owner_id.id != user_id && !wishOwnerCollaborates(wish_object)) {
            var addedBy = wish_object.owner_id.first_name + " " + wish_object.owner_id.last_name;
            html += `<button type="button" class="profile-icon clickable icon-button" title="${escapeHTML(t("Added by {name}, who no longer collaborates on this wishlist. Click to take it over.", {name: isolate(addedBy)}))}" aria-label="${t("Take over this wish")}" ${onClick('takeOverWish', String(wish_object.id), String(wishlist_id), String(user_id), addedBy)}>`;
            html += '<img class="icon-img " src="/assets/user-plus.svg" alt="">'
            html += '</button>'
        }

        // A wish can be on several wishlists its owner manages; the list icon
        // says which and opens the picker that changes them.
        var wishlistCount = wish_object.wishlist_count ? wish_object.wishlist_count : 1;
        var wishlistsTitle = t("Show on other wishlists");
        if(wishlistCount > 1) {
            var otherNames = [];
            for(var k = 0; k < wish_object.wishlists.length; k++) {
                if(wish_object.wishlists[k].id != wishlist_id) {
                    otherNames.push(isolate(wish_object.wishlists[k].name));
                }
            }
            var unnamed = wishlistCount - 1 - otherNames.length;
            if(unnamed > 0) {
                otherNames.push(tPlural(unnamed, "{count} wishlist you can't see", "{count} wishlists you can't see"));
            }
            wishlistsTitle = t("Also on: {wishlists}", {wishlists: otherNames.join(", ")});
        }

        html += `<div class="profile-icon clickable wish-wishlists-icon" title="${escapeHTML(wishlistsTitle)}" ${onClick('manageWishWishlists', String(wish_object.id), String(wishlist_id), String(user_id))}>`;
        html += '<img class="icon-img " src="/assets/list.svg">'
        if(wishlistCount > 1) {
            html += '<span class="wish-wishlists-count unselectable">' + wishlistCount + '</span>'
        }
        html += '</div>'

        var endClaimsLabel = wish_object.occasion === "coming" ? t("Did you get this?") : t("Got it, or still want it?");
        html += claimIconButtonHTML("/assets/check.svg", endClaimsLabel, onClick('openEndClaims', String(wish_object.id)));

        html += `<div class="profile-icon clickable" title="${t("Edit wish")}" ${onClick('editWish', String(wish_object.id), String(wishlist_id), String(group_id), String(user_id))}>`;
        html += '<img class="icon-img " src="/assets/edit.svg">'
        html += '</div>'

        html += `<div class="profile-icon clickable" title="${t("Delete wish")}" ${onClick('deleteWish', String(wish_object.id), String(wishlist_id), String(group_id), String(user_id), wishlistCount, wish_object.editable_everywhere !== false)}>`;
        html += '<img class="icon-img " src="/assets/trash-2.svg">'
        html += '</div>'
    } else if(wish_object.wish_claimable) {
        html += claimIconsHTML(wish_object, quantity, claimedQuantity, wishlist_id, group_id, user_id);
    }
    html += '</div>'

    html += '</div>'

    if(wish_object.image) {
        var imageOnlyClass = wish_object.note === "" ? " image-only" : "";
        html += '<div class="wish-note expanded' + imageOnlyClass + '" style="display: grid !important;" id="wish_' + wish_object.id + '_note" title="' + t("Note") + '">'
    } else {
        html += '<div class="wish-note collapsed" style="display: none !important;" id="wish_' + wish_object.id + '_note" title="' + t("Note") + '">'
    }

    if(wish_object.image) {
        html += `<div class="wish-image-thumbnail clickable" ${onClick('toggle_wish_modal', String(wish_object.id))}>`;
        html += '<img style="width: 100%; height: 100%;" class="wish-image-thumbnail-img" id="wish-image-thumbnail-img-' + wish_object.id  + '" src="/assets/loading.svg">'
        html += '</div>'

        wish_with_image = true
    }

    html += '<div class="wish-note-text">'
    html += userText(wish_object.note)
    html += '</div>'

    html += '</div>'

    html += '</div>'

    return [html, wish_with_image];

}

function toggle_wish(wishid) {
    wishnote = document.getElementById("wish_" + wishid + "_note");
    wishnotearrow = document.getElementById("wish_" + wishid + "_arrow");

    if(wishnote.classList.contains("collapsed")) {
        wishnote.classList.remove("collapsed")
        wishnote.classList.add("expanded")
        wishnote.style.display = "grid"
        wishnotearrow.src = "/assets/chevron-down.svg"
    } else {
        wishnote.classList.remove("expanded")
        wishnote.classList.add("collapsed")
        wishnote.style.display = "none"
        wishnotearrow.src = "/assets/chevron-right.svg"
    }
}

function show_owner_inputs() {
    wishinput = document.getElementById("wish-input");
    wishinput.style.display = "inline-block"
    wishlistedit = document.getElementById("edit-wishlist");
    wishlistedit.style.display = "flex"
    wishlistDelete = document.getElementById("delete-wishlist");
    wishlistDelete.style.display = "flex"
    wishlistGroups = document.getElementById("groups-wishlist");
    wishlistGroups.style.display = "flex"
}

// The tag beside a wish's name when more than one is wanted: how many the
// owner wants, and for claimers how many are claimed.
function wishQuantityTagHTML(quantity, claimedQuantity, manages, claimable) {
    if(quantity <= 1) {
        return '';
    }
    // Only shown for more than one, but other languages have more plural
    // forms than English's two, so each count still goes through tPlural.
    var text = tPlural(quantity, "{count} wanted", "{count} wanted");
    var title = tPlural(quantity, "The owner wants {count} of this.", "The owner wants {count} of this.");
    if(manages) {
        title = tPlural(quantity, "You want {count} of this.", "You want {count} of this.");
    } else if(claimable) {
        var left = quantity - claimedQuantity;
        text = tPlural(claimedQuantity, "{count} of {quantity} claimed", "{count} of {quantity} claimed", {quantity: quantity});
        title = (left > 0 ? tPlural(left, "{count} of {quantity} can still be claimed.", "{count} of {quantity} can still be claimed.", {quantity: quantity}) : tPlural(quantity, "All {count} are claimed.", "All {count} are claimed."));
    }
    return '<div class="wish-price wish-quantity unselectable" title="' + escapeHTML(title) + '">' + escapeHTML(text) + '</div>';
}

// The claim icons a wish shows someone who may claim it: a lock naming the
// others who are buying it, the viewer's own claim, a "chip in" button for
// each claim its organizer opened to others, and a claim button while any
// are left. Someone already on a claim can't join another or claim again.
// Each is a real button whose name says what it does.
function claimIconsHTML(wish_object, quantity, claimedQuantity, wishlist_id, group_id, user_id) {
    var html = '';
    var mine = null;
    var others = [];
    for(var j = 0; j < wish_object.wishclaim.length; j++) {
        var claim = wish_object.wishclaim[j];
        if(claimHasUser(claim, user_id)) {
            mine = claim;
        } else {
            others.push(claim);
        }
    }

    if(others.length > 0) {
        var sentences = [];
        for(var j = 0; j < others.length; j++) {
            sentences.push(claimSentence(others[j], quantity, null));
        }
        var claimedByMessage = sentences.join(" ");
        html += claimIconButtonHTML("/assets/lock.svg", claimedByMessage, onClick('showAlert', claimedByMessage));
    }

    var left = quantity - claimedQuantity;
    var recipient = wish_object.owner_id.first_name + " " + wish_object.owner_id.last_name;
    if(mine) {
        var yourClaim = t("Your claim: {claim}", {claim: claimSentence(mine, quantity, user_id)});
        html += claimIconButtonHTML("/assets/unlock.svg", yourClaim, onClick('change_claim', String(wish_object.id), String(wishlist_id), String(group_id), String(user_id)));
        return html;
    }

    for(var j = 0; j < others.length; j++) {
        if(!others[j].open_to_join) {
            continue;
        }
        var sentence = claimSentence(others[j], quantity, null);
        html += claimIconButtonHTML("/assets/user-plus.svg", t("Chip in: {claim}", {claim: sentence}), onClick('join_claim', String(wish_object.id), String(others[j].id), String(wishlist_id), String(user_id), String(wish_object.name), recipient, sentence));
    }

    if(left > 0) {
        html += claimIconButtonHTML("/assets/check.svg", t("Claim this gift"), onClick('claim_wish', String(wish_object.id), String(wishlist_id), String(user_id), left, quantity, String(wish_object.name), recipient));
    }
    return html;
}

// One of a wish card's claim icons: a button whose title and name are label.
function claimIconButtonHTML(icon, label, action) {
    return `<button type="button" class="profile-icon clickable icon-button" title="${escapeHTML(label)}" aria-label="${escapeHTML(label)}" ${action}><img class="icon-img" src="${icon}" alt=""></button>`;
}

// Opens the dialog that claims a wish: how many (when more than one is left),
// whether others can chip in, and the plan's note and the caller's share.
function claim_wish(wish_id, wishlist_id, user_id, left, quantity, wish_name, recipient) {
    var intro = t("“{name}” for {recipient}.", {name: isolate(wish_name), recipient: isolate(recipient)});
    if(quantity > 1) {
        intro += " " + tPlural(left, "{count} of {quantity} can still be claimed.", "{count} of {quantity} can still be claimed.", {quantity: quantity});
    }
    var html = `<form action="" class="claim-dialog" ${onSubmit('submitClaimWish', String(wish_id), String(wishlist_id), String(user_id))}>`;
    html += `<div class="title-two">${t("Claim this gift")}</div>`;
    html += `<p class="text-body claim-dialog-intro">${escapeHTML(intro)}</p>`;
    html += claimSettingsHTML({units: 1, most: left, open: false});
    html += claimNoteHTML("");
    html += claimShareHTML(null);
    html += claimDialogButtonsHTML(t("Claim"));
    html += `</form>`;
    toggleModal(html);
    return false;
}

function submitClaimWish(wish_id, wishlist_id, user_id) {
    var body = {"wishlist_id": wishlist_id};
    if(!readClaimFields(body, null)) {
        return false;
    }
    return sendClaimDialog("POST", wish_id, "/claim", body, function(result) {
        claimDialogDone(result, wishlist_id, user_id);
    });
}

// Opens the dialog that joins a claim its organizer opened to others. The
// claim's plan stays private to the people on it until the caller joins.
function join_claim(wish_id, claim_id, wishlist_id, user_id, wish_name, recipient, sentence) {
    var html = `<form action="" class="claim-dialog" ${onSubmit('submitJoinClaim', String(wish_id), String(claim_id), String(wishlist_id), String(user_id))}>`;
    html += `<div class="title-two">${t("Chip in")}</div>`;
    html += `<p class="text-body claim-dialog-intro">${escapeHTML(t("“{name}” for {recipient}.", {name: isolate(wish_name), recipient: isolate(recipient)}) + " " + sentence + " " + t("Join them and buy it together."))}</p>`;
    html += claimShareHTML(null);
    html += claimDialogButtonsHTML(t("Chip in"));
    html += `</form>`;
    toggleModal(html);
    return false;
}

function submitJoinClaim(wish_id, claim_id, wishlist_id, user_id) {
    var body = {"claim_id": claim_id, "wishlist_id": wishlist_id};
    if(!readClaimFields(body, null)) {
        return false;
    }
    return sendClaimDialog("POST", wish_id, "/claim/join", body, function(result) {
        claimDialogDone(result, wishlist_id, user_id);
    });
}

// Closes a claim dialog that has been sent and redraws the wishes from the
// API's answer.
function claimDialogDone(result, wishlist_id, user_id) {
    toggleModal(false);
    success(translateAPIMessage(result.message));
    placeWishes(result.wishes, wishlist_id, user_id);
}

// Opens "Your claim" (see claimFunctions.js) for the viewer's claim of a wish.
function change_claim(wish_id, wishlist_id, group_id, user_id) {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) {
            return;
        }
        var result;
        try {
            result = JSON.parse(this.responseText);
        } catch(e) {
            console.log(e +' - Response: ' + this.responseText);
            error(t("Could not reach API."));
            return;
        }
        if(result.error) {
            error(translateAPIMessage(result.error));
            return;
        }
        openClaimDialog(result.claim, user_id, {
            wishlistID: wishlist_id,
            onSaved: function() {
                get_wishes(wishlist_id, group_id, user_id);
            },
            onLeft: function(result) {
                placeWishes(result.wishes, wishlist_id, user_id);
            }
        });
    };
    xhttp.withCredentials = true;
    xhttp.open("GET", api_url + "auth/wishes/" + wish_id + "/claim");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function wishOwnerCollaborates(wish_object) {
    for(var i = 0; i < wish_object.collaborators.length; i++) {
        if(wish_object.collaborators[i].user.id == wish_object.owner_id.id) {
            return true;
        }
    }
    return false;
}

// Asks the wishlist's owner before making them the owner of a wish someone
// since removed from its collaborators added to it.
function takeOverWish(wish_id, wishlist_id, user_id, added_by) {
    var html = `
        <form action="" ${onSubmit('takeOverWishTwo', String(wish_id), String(wishlist_id), String(user_id))}>
            <div class="title-two">${t("Take over wish")}</div>
            <p class="text-body">${escapeHTML(t("You become the owner of this wish, added by {name}. If it is also on a wishlist you don't manage, it is copied onto yours instead.", {name: isolate(added_by)}))}</p>

            <div class="alert alert-danger form-error" id="take-over-error" role="alert" style="display: none;"></div>

            <button id="take-over-submit" type="submit">${t("Take over wish")}</button>
            <button type="button" class="button-secondary" data-on-click="toggleModal">${t("Cancel")}</button>
        </form>
    `;
    toggleModal(html);
    return false;
}

// Shows why the take-over failed inside the form, which stays open.
function showTakeOverError(message) {
    var errorBox = document.getElementById("take-over-error");
    errorBox.textContent = message;
    errorBox.style.display = "block";
    document.getElementById("take-over-submit").disabled = false;
}

function takeOverWishTwo(wish_id, wishlist_id, user_id) {
    var submit = document.getElementById("take-over-submit");
    if(submit.disabled) {
        return false;
    }
    submit.disabled = true;
    document.getElementById("take-over-error").style.display = "none";

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                showTakeOverError(t("Could not reach API."));
                return;
            }

            if(result.error) {
                showTakeOverError(translateAPIMessage(result.error));
            } else {
                toggleModal();
                success(translateAPIMessage(result.message));
                placeWishes(result.wishes, wishlist_id, user_id);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/wishes/" + wish_id + "/wishlists/" + wishlist_id + "/take-over");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function reset_wishlist_info_box(user_id, wishlist_id) {
    var html = `
    <div class="loading-icon-wrapper" id="loading-icon-wrapper-wishlist">
        <img class="loading-icon" src="/assets/loading.svg">
    </div>

    <div id="wishlist-title" class="title">
    </div>

    <div class="text-body" id="wishlist-description">
    </div>

    <div class="text-body" id="wishlist-info">
    </div>

    <div class="wishlist-url-wrapper" id="wishlist-url-wrapper" style="display: none;">
        <div class="wishlist-url-title" id="wishlist-url-title">
        </div>
        <div class="wishlist-url" id="wishlist-url">
            <span class="wishlist-url-span" id="wishlist-url-span"></span>
            <img id="share-wishlist-url-button" class="share-wishlist-url-button clickable hover" src="/assets/copy.svg" style="" title="${t("Click to copy the URL")}" data-on-click="copyPublicLink">
        </div>
    </div>

    <div class="bottom-right-button" id="edit-wishlist" style="display: none;">
        <img class="icon-img  clickable" src="/assets/edit.svg">
    </div>
    `;

    document.getElementById("wishlist-info-box").innerHTML = html;
}

function toggle_wish_modal(wishID) {
    modalHTML = `
        <div class="modalWishImage">
            <img id="modal-img" src="/assets/loading.gif">
        </div>
    `;
    toggleModal(modalHTML);
    GetWishImage(wishID);
}

function GetWishImageThumbail(wishID) {

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error(t("Could not reach API."));
                return;
            }
            
            if(result.error) {

                error(translateAPIMessage(result.error));

            } else {

                PlaceWishImageThumbail(result.image, wishID)
                
            }

        } else {
            // info("Loading week...");
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "both/wishes/" + wishID + "/image?thumbnail=true");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();

    return;

}

function PlaceWishImageThumbail(imageBase64, wishID) {

    document.getElementById("wish-image-thumbnail-img-" + wishID).src = imageBase64

}

function copyPublicLink() {

    /* Get the text field */
    var copyText = document.getElementById("wishlist-url-span").innerHTML

    /* Copy the text inside the text field */
    navigator.clipboard.writeText(copyText)

    alert(t("URL copied to clipboard."))

}


function removeWishlist(wishlistID, userID) {
    window.location.href = "/wishlists";
}

// Whether the signed-in user may change a listed wish on every wishlist it is
// on, as ending its claims takes.
function canEndClaims(wish_object) {
    if(wish_object.editable_everywhere === false) {
        return false;
    }
    if(wish_object.wishlist_owner.id == lastUserId) {
        return true;
    }
    for(var i = 0; i < wish_object.collaborators.length; i++) {
        if(wish_object.collaborators[i].user.id == lastUserId) {
            return true;
        }
    }
    return false;
}

// The wishlist being shown, once it has loaded.
var shownWishlist = null;

// Whether the wishlist's date is still to come. One that doesn't expire has
// no occasion to wait for.
function occasionToCome() {
    return shownWishlist !== null && shownWishlist.expires && new Date(Date.parse(shownWishlist.date)) > new Date();
}

// The wishlist and its wishes load side by side, so this runs after each.
function showAfterOccasionButton() {
    var box = document.getElementById("after-occasion");
    if(box) {
        box.hidden = shownWishlist === null || occasionToCome() || !lastWishes.some(canEndClaims);
    }
}

// The field for how many of a wish were received, for one wanted several of.
function gotQuantityHTML(id, quantity) {
    return `<input type="number" id="${escapeHTML(id)}" min="1" max="${quantity}" step="1" value="${quantity}" inputmode="numeric" autocomplete="off">`;
}

// The number in such a field, or null after saying what is wrong with it.
function readGotQuantity(id) {
    var input = document.getElementById(id);
    var quantity = Number(input.value);
    if(Number.isInteger(quantity) && quantity >= 1 && quantity <= Number(input.max)) {
        return quantity;
    }
    showClaimDialogError(tPlural(Number(input.max), "Write how many you got, from 1 to {count}.", "Write how many you got, from 1 to {count}."));
    input.focus();
    return null;
}

// What to know before marking a wish as received while someone may be about
// to give it, by its occasion (see models.WishOccasionComing), or "".
function gotItWarning(wish) {
    if(wish.occasion === "coming") {
        return occasionToCome()
            ? t("The date of this wishlist hasn't passed. In case someone had claimed it, they'll see that you have it.")
            : t("It is also on a wishlist whose date hasn't passed. In case someone had claimed it, they'll see that you have it.");
    }
    return wish.occasion === "none" ? t("This wishlist has no date. In case someone had claimed it, they'll see that you have it.") : "";
}

// Asks whether whoever manages a wish got it or still wants it. The dialog
// and the answer only depend on the dates of the wish's wishlists, never on
// whether it is claimed: they mustn't learn that. Before the date there is no
// "Still want it", as it would let a second person buy the wish.
function openEndClaims(wish_id) {
    var wish = lastWishes.find(function(wish) { return wish.id === wish_id; });
    if(!wish) {
        return false;
    }
    var quantity = wish.quantity ? wish.quantity : 1;
    var html = `<form action="" class="claim-dialog" ${onSubmit('submitEndClaims', String(wish_id), "got-it")}>`;
    html += `<div class="title-two">${t("Did you get this?")}</div>`;
    html += `<p class="text-body claim-dialog-intro">${userText(wish.name)}</p>`;
    if(wish.editable_everywhere === false) {
        html += `<p class="text-body">${t("It is also on wishlists you can't change, so only someone who can change them all can answer.")}</p>`;
        html += `<button type="button" class="button-secondary" data-on-click="toggleModal">${t("Close")}</button>`;
        html += `</form>`;
        toggleModal(html);
        return false;
    }
    var warning = gotItWarning(wish);
    if(warning) {
        html += `<p class="form-hint end-claims-hint">${warning}</p>`;
    }
    if(quantity > 1) {
        html += `<label class="form-label" for="got-quantity">${t("How many did you get?")}</label>`;
        html += gotQuantityHTML("got-quantity", quantity);
    }
    html += `<button type="submit" aria-describedby="end-claims-got-hint">${t("Got it")}</button>`;
    html += `<p class="form-hint end-claims-hint" id="end-claims-got-hint">${quantity > 1 ? t("They move to your received gifts. If you got fewer than you want, the rest stay, and can be claimed again.") : t("It moves from your wishlists to your received gifts.")}</p>`;
    if(wish.occasion !== "coming") {
        html += `<button type="button" aria-describedby="end-claims-want-hint" ${onClick('submitEndClaims', String(wish_id), "still-want")}>${t("Still want it")}</button>`;
        html += `<p class="form-hint end-claims-hint" id="end-claims-want-hint">${wish.occasion === "none"
            ? t("It stays. In case someone had claimed it, their claim ends and someone else can claim it.")
            : t("It stays, and can be claimed again in case someone had claimed it.")}</p>`;
    }
    html += `<div class="alert alert-danger form-error" id="claim-dialog-error" role="alert" style="display: none;"></div>`;
    html += `<button type="button" class="button-secondary" data-on-click="toggleModal">${t("Cancel")}</button>`;
    html += `</form>`;
    toggleModal(html);
    return false;
}

function submitEndClaims(wish_id, answer) {
    var body = null;
    var wish = lastWishes.find(function(wish) { return wish.id === wish_id; });
    if(answer === "still-want" && wish && wish.occasion === "none" && !confirm(t("Can this wish be claimed again? In case someone had claimed it, their claim ends, even if they have bought it. You can't undo this."))) {
        return false;
    }
    if(answer === "got-it" && document.getElementById("got-quantity")) {
        var quantity = readGotQuantity("got-quantity");
        if(quantity === null) {
            return false;
        }
        body = {quantity: quantity};
    }
    return sendEndClaims("auth/wishes/" + wish_id + "/" + answer + "?wishlist=" + lastWishlistId, body);
}

// A checklist of the wishlist's wishes for once its occasion is over: what
// became of each, saved together.
function openAfterOccasion() {
    var html = `<form action="" class="claim-dialog" ${onSubmit('submitAfterOccasion')}>`;
    html += `<div class="title-two">${t("After the occasion")}</div>`;
    html += `<p class="text-body claim-dialog-intro">${t("What became of each wish? Those you got move to your received gifts. Those you still want can be claimed again.")}</p>`;
    var skipped = 0;
    var coming = 0;
    for(var i = 0; i < lastWishes.length; i++) {
        var wish = lastWishes[i];
        if(!canEndClaims(wish)) {
            skipped++;
            continue;
        }
        var id = "after-occasion-" + wish.id;
        html += `<div class="after-occasion-row">`;
        html += `<label for="${escapeHTML(id)}">${userText(wish.name)}</label>`;
        html += `<select id="${escapeHTML(id)}" data-wish="${escapeHTML(wish.id)}" autocomplete="off" ${onChange('showGotQuantity', String(wish.id))}>`;
        html += `<option value="" selected>${t("Leave as is")}</option>`;
        html += `<option value="got">${t("Got it")}</option>`;
        if(wish.occasion === "coming") {
            coming++;
        } else {
            html += `<option value="still_want">${t("Still want it")}</option>`;
        }
        html += `</select>`;
        if(wish.quantity > 1) {
            html += `<div class="after-occasion-quantity" id="got-quantity-box-${escapeHTML(wish.id)}" hidden>`;
            html += `<label for="got-quantity-${escapeHTML(wish.id)}">${t("How many did you get?")}</label>`;
            html += gotQuantityHTML("got-quantity-" + wish.id, wish.quantity);
            html += `</div>`;
        }
        html += `</div>`;
    }
    if(skipped > 0) {
        html += `<p class="form-hint">${escapeHTML(tPlural(skipped, "{count} wish is left out, as it is also on wishlists you can't change.", "{count} wishes are left out, as they are also on wishlists you can't change."))}</p>`;
    }
    if(coming > 0) {
        html += `<p class="form-hint">${escapeHTML(tPlural(coming, "{count} wish is also on a wishlist whose date hasn't passed, so you can only say that you got it.", "{count} wishes are also on wishlists whose date hasn't passed, so you can only say that you got them."))}</p>`;
    }
    html += claimDialogButtonsHTML(t("Save answers"));
    html += `</form>`;
    toggleModal(html);
    return false;
}

// Asks how many were received once "Got it" is picked for a wish that several
// are wanted of.
function showGotQuantity(wish_id) {
    var box = document.getElementById("got-quantity-box-" + wish_id);
    if(box) {
        box.hidden = document.getElementById("after-occasion-" + wish_id).value !== "got";
    }
}

function submitAfterOccasion() {
    var body = {got: [], got_quantities: {}, still_want: []};
    var answers = document.querySelectorAll(".after-occasion-row select");
    for(var i = 0; i < answers.length; i++) {
        if(answers[i].value) {
            var wish_id = answers[i].getAttribute("data-wish");
            body[answers[i].value].push(wish_id);
            if(answers[i].value === "got" && document.getElementById("got-quantity-" + wish_id)) {
                var quantity = readGotQuantity("got-quantity-" + wish_id);
                if(quantity === null) {
                    return false;
                }
                body.got_quantities[wish_id] = quantity;
            }
        }
    }
    if(body.got.length + body.still_want.length == 0) {
        showClaimDialogError(t("Choose what became of at least one wish."));
        if(answers.length > 0) {
            answers[0].focus();
        }
        return false;
    }
    var undated = lastWishes.some(function(wish) { return wish.occasion === "none" && body.still_want.indexOf(wish.id) !== -1; });
    if(undated && !confirm(t("Can the wishes you still want be claimed again? In case someone had claimed them, their claims end, even if they have bought them. You can't undo this."))) {
        return false;
    }
    return sendEndClaims("auth/wishlists/" + lastWishlistId + "/after-occasion", body);
}

// Sends either dialog's answer, and draws the wishes left. Errors stay in the
// open dialog.
function sendEndClaims(path, body) {
    var buttons = document.querySelectorAll("#modalContent button");
    var enable = function(enabled) {
        for(var i = 0; i < buttons.length; i++) {
            buttons[i].disabled = !enabled;
        }
    };
    enable(false);

    var wishlist_id = lastWishlistId;
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) {
            return;
        }
        var result;
        try {
            result = JSON.parse(this.responseText);
        } catch(e) {
            console.log(e +' - Response: ' + this.responseText);
            showClaimDialogError(t("Could not reach API."));
            enable(true);
            return;
        }

        if(result.error) {
            showClaimDialogError(translateAPIMessage(result.error));
            enable(true);
        } else {
            placeWishes(result.wishes, wishlist_id, lastUserId);
            refreshCategories(wishlist_id);
            success(translateAPIMessage(result.message));
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + path);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(body ? JSON.stringify(body) : null);
    return false;
}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    openEndClaims,
    submitEndClaims,
    openAfterOccasion,
    submitAfterOccasion,
    showGotQuantity,
    toggle_wish,
    claim_wish,
    submitClaimWish,
    join_claim,
    submitJoinClaim,
    change_claim,
    toggle_wish_modal,
    copyPublicLink,
    takeOverWish,
    takeOverWishTwo,
});
