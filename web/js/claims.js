// The "My claims" page: every live claim of the signed-in user, grouped by
// the wishlist (the occasion) they see it through, with a dialog to plan each
// gift with whoever is buying it with them.

// The claims as GET /claims last listed them, and the signed-in user.
var myClaims = [];
var claimsUserID = "";

// The server's currency, which formatPrice reads; set from the claims listed.
var currency = "";
var currency_padding = true;
var currency_left = false;

function load_page(result) {
    var user_id = "";
    if(result !== false) {
        try {
            var login_data = JSON.parse(result);
            user_id = login_data.data.id;
            admin = login_data.data.admin;
        } catch {
            admin = false;
        }
        showAdminMenu(admin);
    }
    claimsUserID = user_id;

    var html = `
                <!-- The Modal -->
                <div id="myModal" class="modal closed">
                    <button type="button" class="close" aria-label="${t("Close")}" data-on-click="toggleModal">&times;</button>
                    <div class="modalContent" id="modalContent">
                    </div>
                    <div id="caption"></div>
                </div>

                <div class="" id="front-page">

                    <div class="module">
                        <div class="title">
                            ${t("My claims")}
                        </div>
                        <div class="text-body" style="text-align: center;">
                            ${t("The gifts you're buying, from every wishlist shared with you. Only you and the people buying with you can see this.")}
                        </div>
                    </div>

                    <div class="module claims" id="claims-box">
                        <div class="loading-icon-wrapper" id="loading-icon-wrapper">
                            <img class="loading-icon" src="/assets/loading.svg" alt="">
                        </div>
                    </div>

                </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = t("My claims");
    clearResponse();

    if(result !== false) {
        showLoggedInMenu();
        getMyClaims();
    } else {
        showLoggedOutMenu();
        invalid_session();
    }
}

function getMyClaims() {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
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
            } else {
                clearResponse();
                myClaims = result.claims ? result.claims : [];
                placeClaims();
                openClaimFromHash();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/claims");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

// What the signed-in user pays toward a claim, or null.
function ownContribution(claim) {
    return claimContributionOf(claim, claimsUserID);
}

// Whether a wishlist's date has passed, as the API sorted the claims by.
function occasionPassed(wishlist) {
    return wishlist.expires && wishlist.date && new Date(Date.parse(wishlist.date)) < new Date();
}

// The prices on the page use the currency the server is set up with, which
// every wish carries.
function useCurrencyOf(entry) {
    currency = entry.wish.currency;
    currency_padding = entry.wish.currency_padding;
    currency_left = entry.wish.currency_left;
}

// Groups the claims by the wishlist they're seen through, in the API's order:
// coming occasions first, then those that don't expire, then past ones.
function claimOccasions() {
    var occasions = [];
    var byID = {};
    for(var i = 0; i < myClaims.length; i++) {
        var entry = myClaims[i];
        if(!ownClaimOf(entry)) {
            continue;
        }
        var occasion = byID[entry.wishlist.id];
        if(!occasion) {
            occasion = {wishlist: entry.wishlist, entries: []};
            byID[entry.wishlist.id] = occasion;
            occasions.push(occasion);
        }
        occasion.entries.push(entry);
    }
    return occasions;
}

function placeClaims() {
    var box = document.getElementById("claims-box");
    var occasions = claimOccasions();

    if(occasions.length == 0) {
        box.innerHTML = `<p class="text-body claims-empty">${t("You haven't claimed any wishes yet. Claim one on a wishlist shared with you, and it shows up here.")}</p>`;
        return;
    }
    useCurrencyOf(occasions[0].entries[0]);

    var coming = "";
    var past = "";
    var pastCount = 0;
    for(var i = 0; i < occasions.length; i++) {
        if(occasionPassed(occasions[i].wishlist)) {
            past += occasionHTML(occasions[i]);
            pastCount++;
        } else {
            coming += occasionHTML(occasions[i]);
        }
    }

    var html = coming;
    if(pastCount > 0) {
        html += `<details class="claims-past">`;
        html += `<summary class="title-two">${escapeHTML(tPlural(pastCount, "{count} past occasion", "{count} past occasions"))}</summary>`;
        html += past;
        html += `</details>`;
    }
    box.innerHTML = html;
}

// The people a gift on an occasion is for: the owners of its wishes, which
// on a shared wishlist may be more than one.
function occasionRecipients(occasion) {
    var names = [];
    for(var i = 0; i < occasion.entries.length; i++) {
        var owner = occasion.entries[i].wish.owner_id;
        var name = owner.first_name + " " + owner.last_name;
        if(names.indexOf(name) < 0) {
            names.push(name);
        }
    }
    return names;
}

function occasionHTML(occasion) {
    var wishlist = occasion.wishlist;
    var headingID = "occasion-" + wishlist.id;

    var yourShare = 0;
    var anyShare = false;
    for(var i = 0; i < occasion.entries.length; i++) {
        var amount = ownContribution(ownClaimOf(occasion.entries[i]));
        if(typeof amount === "number") {
            yourShare += amount;
            anyShare = true;
        }
    }

    var html = `<section class="claim-occasion" aria-labelledby="${escapeHTML(headingID)}">`;
    html += `<div class="claim-occasion-header">`;
    html += `<h2 class="title-two claim-occasion-title" id="${escapeHTML(headingID)}"><a href="/wishlists/${encodeURIComponent(wishlist.id)}">${escapeHTML(wishlist.name)}</a></h2>`;
    html += `<div class="claim-occasion-meta">`;
    html += `<span class="text-body">${escapeHTML(t("For {names}", {names: joinNames(occasionRecipients(occasion))}))}</span>`;
    if(wishlist.expires && wishlist.date) {
        html += `<span class="wish-price" title="${t("Date")}">${escapeHTML(GetDateString(new Date(Date.parse(wishlist.date))))}</span>`;
    }
    if(anyShare) {
        html += `<span class="wish-price wish-quantity">${escapeHTML(t("Your share {amount}", {amount: plainPrice(yourShare)}))}</span>`;
    }
    html += `</div>`;
    html += `</div>`;

    for(var j = 0; j < occasion.entries.length; j++) {
        html += claimCardHTML(occasion.entries[j]);
    }
    html += `</section>`;
    return html;
}

function claimCardHTML(entry) {
    var wish = entry.wish;
    var claim = ownClaimOf(entry);
    var quantity = wish.quantity ? wish.quantity : 1;
    var planTitle = t("Plan this gift");

    var html = `<div class="wish-wrapper claim-card" id="claim-${escapeHTML(claim.id)}">`;
    html += `<div class="wish">`;

    html += `<div class="wish-updatedat">${progressPillHTML(claim.plan.progress)}</div>`;

    html += `<div class="wish-title">`;
    html += `<div class="profile-icon"><img class="icon-img" src="/assets/gift.svg" alt=""></div>`;
    html += `<span class="wish-title-text">${escapeHTML(wish.name)}</span>`;
    var price = formatPrice(wish.price);
    if(price) {
        html += `<span class="wish-price unselectable" title="${t("Price")}">${price}</span>`;
    }
    html += `</div>`;

    html += `<div class="profile">`;
    html += `<button type="button" class="claim-plan-button" ${onClick('openClaimPlan', String(claim.id))}>${planTitle}</button>`;
    html += `<a class="profile-icon clickable icon-button" href="/wishlists/${encodeURIComponent(entry.wishlist.id)}" title="${t("Open wishlist")}" aria-label="${t("Open wishlist")}">`;
    html += `<img class="icon-img" src="/assets/arrow-right.svg" alt="">`;
    html += `</a>`;
    html += `</div>`;

    html += `</div>`;

    html += `<div class="claim-summary">`;
    html += `<p class="claim-summary-line">${escapeHTML(claimSentence(claim, quantity, claimsUserID))}</p>`;
    if(claim.plan.note) {
        html += `<p class="claim-summary-note">${escapeHTML(claim.plan.note)}</p>`;
    }
    html += `</div>`;

    html += `</div>`;
    return html;
}

// The listed wish whose claim has this ID, or null.
function claimEntry(claimID) {
    for(var i = 0; i < myClaims.length; i++) {
        var claim = ownClaimOf(myClaims[i]);
        if(claim && claim.id === claimID) {
            return myClaims[i];
        }
    }
    return null;
}

// Opens "Your claim" for the claim a link to /claims#claim-<id> names, as the
// front page's gifts to buy link to it.
function openClaimFromHash() {
    var prefix = "#claim-";
    if(window.location.hash.indexOf(prefix) !== 0) {
        return;
    }
    var claimID = decodeURIComponent(window.location.hash.substring(prefix.length));
    if(claimEntry(claimID)) {
        openClaimPlan(claimID);
    }
}

// Opens "Your claim" for a listed claim, redrawing the list once it changes.
function openClaimPlan(claimID) {
    var entry = claimEntry(claimID);
    if(!entry) {
        return false;
    }
    return openClaimDialog(entry, claimsUserID, {
        onSaved: function(claim) {
            for(var i = 0; i < myClaims.length; i++) {
                if(myClaims[i].wish.id === claim.wish.id) {
                    myClaims[i] = claim;
                }
            }
            placeClaims();
            focusClaimCard(claimID);
        },
        onLeft: function() {
            for(var i = 0; i < myClaims.length; i++) {
                if(myClaims[i].wish.id === entry.wish.id) {
                    myClaims.splice(i, 1);
                    break;
                }
            }
            placeClaims();
        }
    });
}

// Puts the focus back on a claim card's plan button, as the dialog it opened
// closes.
function focusClaimCard(claimID) {
    var card = document.getElementById("claim-" + claimID);
    var planButton = card ? card.querySelector("button.claim-plan-button") : null;
    if(planButton) {
        planButton.focus();
    }
}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    openClaimPlan
});
