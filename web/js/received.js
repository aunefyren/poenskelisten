// The "Received gifts" page: the wishes the signed-in user, or someone they
// share a wishlist with, has marked as received. It says nothing about who
// gave them, or whether anyone had claimed them.

// The wishes as GET /wishes/received last listed them, and the signed-in user.
var receivedWishes = [];
var receivedUserID = "";

// The server's currency, which formatPrice reads; set from the wishes listed.
var currency = "";
var currency_padding = true;
var currency_left = false;

function load_page(result) {
    if(result !== false) {
        try {
            var login_data = JSON.parse(result);
            receivedUserID = login_data.data.id;
            admin = login_data.data.admin;
        } catch {
            admin = false;
        }
        showAdminMenu(admin);
    }

    var html = `
                ${modalMarkup()}

                <div class="" id="front-page">

                    <div class="module">
                        <div class="title">
                            ${t("Received gifts")}
                        </div>
                        <div class="text-body" style="text-align: center;">
                            ${t("The wishes you've marked as received, from your own wishlists and those you collaborate on.")}
                        </div>
                        <a class="received-link" href="/wishlists">${t("Back to wishlists")}</a>
                    </div>

                    <div class="module">
                        <div class="wishes" id="received-box">
                            <div class="loading-icon-wrapper" id="loading-icon-wrapper">
                                <img class="loading-icon" src="/assets/loading.svg" alt="">
                            </div>
                        </div>
                    </div>

                </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = t("Received gifts");
    clearResponse();

    if(result !== false) {
        showLoggedInMenu();
        getReceivedWishes();
    } else {
        showLoggedOutMenu();
        invalid_session();
    }
}

// Sends a request, and passes onDone the answer. onError(message) shows why
// it failed, above the page when left out.
function sendReceivedRequest(method, path, body, onDone, onError) {
    var fail = onError ? onError : error;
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
            fail(t("Could not reach API."));
            return;
        }
        if(result.error) {
            fail(translateAPIMessage(result.error));
        } else {
            onDone(result);
        }
    };
    xhttp.withCredentials = true;
    xhttp.open(method, api_url + path);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(body ? JSON.stringify(body) : null);
}

function getReceivedWishes() {
    sendReceivedRequest("get", "auth/wishes/received", null, function(result) {
        receivedWishes = result.wishes;
        placeReceivedWishes();
    });
}

function placeReceivedWishes() {
    var box = document.getElementById("received-box");
    if(receivedWishes.length == 0) {
        box.innerHTML = `<p class="text-body claims-empty">${t("Nothing here yet. When you get something from a wishlist, choose the check mark on the wish to move it here.")}</p>`;
        return;
    }
    currency = receivedWishes[0].currency;
    currency_padding = receivedWishes[0].currency_padding;
    currency_left = receivedWishes[0].currency_left;

    var html = "";
    for(var i = 0; i < receivedWishes.length; i++) {
        html += receivedWishHTML(receivedWishes[i]);
    }
    box.innerHTML = html;
    for(var i = 0; i < receivedWishes.length; i++) {
        if(receivedWishes[i].image) {
            loadReceivedImage(receivedWishes[i].id, true, "received-image-" + receivedWishes[i].id);
        }
    }
}

function receivedIconHTML(icon, label, action) {
    return `<button type="button" class="profile-icon clickable icon-button" title="${escapeHTML(label)}" aria-label="${escapeHTML(label)}" ${action}><img class="icon-img" src="${icon}" alt=""></button>`;
}

function receivedWishHTML(wish) {
    var id = String(wish.id);
    var html = `<div class="wish-wrapper" id="received-${escapeHTML(id)}">`;
    html += `<div class="wish">`;
    html += `<div class="wish-updatedat" title="${t("Received")}"><div class="wish-updatedat-date">${escapeHTML(GetDateString(new Date(Date.parse(wish.received_at))))}</div></div>`;

    html += `<div class="wish-title">`;
    html += `<div class="profile-icon"><img class="icon-img" src="/assets/gift.svg" alt=""></div>`;
    html += `<span class="wish-title-text">${userText(wish.name)}</span>`;
    var price = formatPrice(wish.price);
    if(price) {
        html += `<span class="wish-price unselectable" title="${t("Price")}">${price}</span>`;
    }
    html += `</div>`;

    html += `<div class="profile">`;
    if(wish.url !== "") {
        html += receivedIconHTML("/assets/link.svg", t("Go to webpage"), onClick('openURLModal', wish.url));
    }
    if(wish.can_change) {
        html += `<button type="button" class="claim-plan-button" ${onClick('openPutBack', id)}>${t("Put back")}</button>`;
        html += receivedIconHTML("/assets/trash-2.svg", t("Delete wish"), onClick('deleteReceived', id));
    }
    html += `</div>`;
    html += `</div>`;

    if(wish.note !== "" || wish.image) {
        var imageOnlyClass = wish.note === "" ? " image-only" : "";
        html += `<div class="wish-note${imageOnlyClass}">`;
        if(wish.image) {
            html += `<button type="button" class="wish-image-thumbnail received-thumbnail clickable" aria-label="${t("Show the image")}" ${onClick('openReceivedImage', id)}>`;
            html += `<img class="wish-image-thumbnail-img" id="received-image-${escapeHTML(id)}" src="/assets/loading.svg" alt="">`;
            html += `</button>`;
        }
        html += `<div class="wish-note-text">${userText(wish.note)}</div>`;
        html += `</div>`;
    }

    // Whose it is matters only on a list shared with others.
    var facts = [];
    if(wish.quantity > 1) {
        facts.push(tPlural(wish.quantity, "You got {count} of these.", "You got {count} of these."));
    }
    if(wish.owner.id !== receivedUserID) {
        facts.push(t("For {names}", {names: isolate(wish.owner.first_name + " " + wish.owner.last_name)}));
    }
    if(wish.wishlists.length > 0) {
        facts.push(t("From {wishlists}", {wishlists: joinNames(wish.wishlists.map(function(wishlist) { return wishlist.name; }))}));
    }
    if(facts.length > 0) {
        html += `<div class="claim-summary">`;
        for(var i = 0; i < facts.length; i++) {
            html += `<p class="claim-summary-line">${escapeHTML(facts[i])}</p>`;
        }
        html += `</div>`;
    }

    html += `</div>`;
    return html;
}

function loadReceivedImage(wishID, thumbnail, elementID) {
    sendReceivedRequest("get", "both/wishes/" + wishID + "/image" + (thumbnail ? "?thumbnail=true" : ""), null, function(result) {
        var image = document.getElementById(elementID);
        if(image) {
            image.src = result.image;
        }
    });
}

function openReceivedImage(wishID) {
    toggleModal(`<div class="modalWishImage"><img id="modal-img" src="/assets/loading.gif" alt=""></div>`);
    loadReceivedImage(wishID, false, "modal-img");
    return false;
}

function receivedWish(wishID) {
    for(var i = 0; i < receivedWishes.length; i++) {
        if(receivedWishes[i].id === wishID) {
            return receivedWishes[i];
        }
    }
    return null;
}

// Asks why a wish goes back: undoing a mistake restores it exactly as it was,
// and wanting another leaves it free to claim. A wish whose wishlists are all
// gone needs one picked for it first.
function openPutBack(wishID) {
    var wish = receivedWish(wishID);
    if(!wish) {
        return false;
    }
    if(!wish.needs_wishlist) {
        showPutBack(wish, []);
        return false;
    }
    sendReceivedRequest("get", "auth/wishlists?owned=true", null, function(result) {
        showPutBack(wish, result.wishlists);
    });
    return false;
}

function showPutBack(wish, wishlists) {
    var html = `<form action="" class="claim-dialog" ${onSubmit('putBack', String(wish.id), true)}>`;
    html += `<div class="title-two">${t("Put back")}</div>`;
    html += `<p class="text-body claim-dialog-intro">${userText(wish.name)}</p>`;
    if(wish.needs_wishlist && wishlists.length == 0) {
        html += `<p class="text-body">${t("The wishlist it was on is gone. Create a wishlist first, and put it back on that.")}</p>`;
        html += `<button type="button" class="button-secondary" data-on-click="toggleModal">${t("Close")}</button>`;
        html += `</form>`;
        toggleModal(html);
        return;
    }
    if(wish.needs_wishlist) {
        html += `<label class="form-label" for="put-back-wishlist">${t("Wishlist")}</label>`;
        html += `<select id="put-back-wishlist" autocomplete="off" aria-describedby="put-back-wishlist-hint">`;
        for(var i = 0; i < wishlists.length; i++) {
            html += `<option value="${escapeHTML(wishlists[i].id)}">${escapeHTML(wishlists[i].name)}</option>`;
        }
        html += `</select>`;
        html += `<p class="form-hint" id="put-back-wishlist-hint">${t("The wishlist it was on is gone, so choose another.")}</p>`;
    }
    if(wish.adds_to_wish || wish.rest_received) {
        html += `<button type="submit" aria-describedby="put-back-adds-hint">${t("Put back")}</button>`;
        html += `<p class="form-hint end-claims-hint" id="put-back-adds-hint">${escapeHTML(wish.adds_to_wish
            ? tPlural(wish.quantity, "The rest of this wish is still on your wishlist. This adds {count} to it.", "The rest of this wish is still on your wishlist. This adds {count} to it.")
            : tPlural(wish.quantity, "You will want {count} again. The rest stay in your received gifts.", "You will want {count} again. The rest stay in your received gifts."))}</p>`;
    } else {
        html += `<button type="submit" aria-describedby="put-back-undo-hint">${t("Marked by mistake")}</button>`;
        html += `<p class="form-hint end-claims-hint" id="put-back-undo-hint">${t("It goes back as if you hadn't marked it.")}</p>`;
        html += `<button type="button" aria-describedby="put-back-another-hint" ${onClick('putBack', String(wish.id), false)}>${t("I want another")}</button>`;
        html += `<p class="form-hint end-claims-hint" id="put-back-another-hint">${t("It goes back as a new wish anyone can claim.")}</p>`;
    }
    html += `<div class="alert alert-danger form-error" id="put-back-error" role="alert" style="display: none;"></div>`;
    html += `<button type="button" class="button-secondary" data-on-click="toggleModal">${t("Cancel")}</button>`;
    html += `</form>`;
    toggleModal(html);
}

function putBack(wishID, undo) {
    var body = {undo: undo};
    var wishlist = document.getElementById("put-back-wishlist");
    if(wishlist) {
        body.wishlist_id = wishlist.value;
    }
    var buttons = document.querySelectorAll("#modalContent button");
    var enable = function(enabled) {
        for(var i = 0; i < buttons.length; i++) {
            buttons[i].disabled = !enabled;
        }
    };
    enable(false);
    sendReceivedRequest("post", "auth/wishes/" + wishID + "/put-back", body, function(result) {
        // Loaded anew, as the other parts of a wish received in several may
        // have changed too.
        getReceivedWishes();
        success(translateAPIMessage(result.message));
    }, function(message) {
        enable(true);
        var errorBox = document.getElementById("put-back-error");
        if(!errorBox) {
            error(message);
            return;
        }
        errorBox.textContent = message;
        errorBox.style.display = "block";
        errorBox.scrollIntoView({ block: "nearest" });
    });
    return false;
}

function deleteReceived(wishID) {
    if(!confirm(t("Are you sure you want to delete this wish for good?"))) {
        return false;
    }
    sendReceivedRequest("delete", "auth/wishes/" + wishID + "/received", null, function(result) {
        dropReceived(wishID);
        success(translateAPIMessage(result.message));
    });
    return false;
}

function dropReceived(wishID) {
    receivedWishes = receivedWishes.filter(function(wish) { return wish.id !== wishID; });
    placeReceivedWishes();
}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    openReceivedImage,
    openPutBack,
    putBack,
    deleteReceived
});
