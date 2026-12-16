// The claim dialogs the wishlist page and the "My claims" page share: "Your
// claim", one place for everything about a claim you're on (how many it
// covers and whether others can chip in, for its organizer; its progress,
// note and who pays what, for everyone on it; and unclaiming or leaving it),
// and the fields that claiming or chipping in start the plan with. Prices use
// the page's currency, currency_padding and currency_left.

// The progress a claim moves through, in order.
var CLAIM_PROGRESS_STEPS = ["planned", "bought", "given"];

// The "Your claim" dialog open now: the claim as GET /wishes/:id/claim or
// GET /claims returns it (entry), the signed-in user, the values it opened
// with, and the page's options (see openClaimDialog).
var claimDialog = null;

// The caller's own claim of a wish as the claim endpoints return it: the one
// the API filled the plan in on.
function ownClaimOf(entry) {
    var claims = entry.wish.wishclaim ? entry.wish.wishclaim : [];
    for(var i = 0; i < claims.length; i++) {
        if(claims[i].plan) {
            return claims[i];
        }
    }
    return null;
}

// What a user pays toward a claim, or null.
function claimContributionOf(claim, userID) {
    var contributions = claim.plan.contributions ? claim.plan.contributions : [];
    for(var i = 0; i < contributions.length; i++) {
        if(contributions[i].user.id === userID) {
            return contributions[i].amount;
        }
    }
    return null;
}

// An amount in the server's currency as plain text, for text that is
// escaped as a whole: formatPrice returns HTML, and shows nothing for 0.
function plainPrice(amount) {
    var number = formatNumber(amount);
    if(typeof currency !== "string" || currency === "") {
        return number;
    }
    var space = currency_padding ? " " : "";
    return currency_left ? currency + space + number : number + space + currency;
}

function progressLabel(progress) {
    if(progress === "bought") {
        return t("Bought");
    } else if(progress === "given") {
        return t("Given");
    }
    return t("Planned");
}

function progressPillHTML(progress) {
    var known = CLAIM_PROGRESS_STEPS.indexOf(progress) >= 0 ? progress : "planned";
    return `<span class="claim-progress claim-progress-${known}">${escapeHTML(progressLabel(known))}</span>`;
}

// A person on a claim by name, or "Someone" for one hidden from the viewer.
function claimPersonName(user) {
    if(user.first_name === "Hidden" && user.last_name === "User") {
        return t("Someone");
    }
    return user.first_name + " " + user.last_name;
}

// How many the caller is buying and whether others can chip in, for a new
// claim or its organizer. settings is {units, most, open}: the units the claim
// covers, the most it may, and whether others can chip in now. The number is
// only asked for when the claim may cover more than one.
function claimSettingsHTML(settings) {
    var html = '';
    if(settings.most > 1) {
        html += `<label class="form-label" for="claim_quantity">${t("How many are you buying?")}</label>`;
        html += `<input type="number" id="claim_quantity" name="claim_quantity" min="1" max="${settings.most}" step="1" value="${settings.units}" autocomplete="off" required aria-describedby="claim-quantity-hint">`;
        html += `<p class="form-hint" id="claim-quantity-hint">${escapeHTML(tPlural(settings.most, "You can buy up to {count}.", "You can buy up to {count}."))}</p>`;
    }
    html += `<div class="form-check">`;
    html += `<input class="clickable" type="checkbox" id="claim_open_to_join" aria-describedby="claim-open-hint"${settings.open ? " checked" : ""}>`;
    html += `<label for="claim_open_to_join" class="clickable">${t("Others can chip in")}</label>`;
    html += `</div>`;
    html += `<p class="form-hint" id="claim-open-hint">${t("Others who can claim this wish can join you and share the cost.")}</p>`;
    return html;
}

// The note everyone on a claim shares.
function claimNoteHTML(note) {
    var html = `<label class="form-label" for="claim_note">${t("Note for everyone buying this")} <span class="form-label-optional">${t("(optional)")}</span></label>`;
    html += `<textarea id="claim_note" name="claim_note" rows="3" maxlength="1000" autocomplete="off">${escapeHTML(note)}</textarea>`;
    return html;
}

// What the caller pays toward a claim, or null for nothing set.
function claimShareHTML(share) {
    var html = `<label class="form-label" for="claim_share">${t("Your share")} <span class="form-label-optional">${t("(optional)")}</span></label>`;
    html += `<input type="number" id="claim_share" name="claim_share" min="0" step="0.01" inputmode="decimal" autocomplete="off" value="${typeof share === "number" ? escapeHTML(String(share)) : ""}" aria-describedby="claim-share-hint">`;
    html += `<p class="form-hint" id="claim-share-hint">${t("What you pay toward this gift. Everyone buying it sees it.")}</p>`;
    return html;
}

// The error box and buttons that end every claim dialog.
function claimDialogButtonsHTML(submitText) {
    var html = `<div class="alert alert-danger form-error" id="claim-dialog-error" role="alert" style="display: none;"></div>`;
    html += `<button type="submit" id="claim-dialog-submit">${escapeHTML(submitText)}</button>`;
    html += `<button type="button" class="button-secondary" data-on-click="toggleModal">${t("Cancel")}</button>`;
    return html;
}

function showClaimDialogError(message) {
    var errorBox = document.getElementById("claim-dialog-error");
    if(!errorBox) {
        error(message);
        return;
    }
    errorBox.textContent = message;
    errorBox.style.display = "block";
    errorBox.scrollIntoView({ block: "nearest" });
}

// Reads the claim dialog's fields into body as the API names them. Only the
// fields the dialog has are read; with previous, only the ones that differ
// from it are. It returns false, having shown why, when one can't be sent.
function readClaimFields(body, previous) {
    var errorBox = document.getElementById("claim-dialog-error");
    if(errorBox) {
        errorBox.style.display = "none";
    }

    var quantityInput = document.getElementById("claim_quantity");
    if(quantityInput) {
        var units = parseInt(quantityInput.value, 10);
        if(isNaN(units) || units < 1 || !quantityInput.validity.valid) {
            showClaimDialogError(tPlural(parseInt(quantityInput.max, 10), "Choose how many you are buying, from 1 to {count}.", "Choose how many you are buying, from 1 to {count}."));
            quantityInput.focus();
            return false;
        }
        if(!previous || units !== previous.units) {
            body.quantity = units;
        }
    }

    var openInput = document.getElementById("claim_open_to_join");
    if(openInput && (!previous || openInput.checked !== previous.open)) {
        body.open_to_join = openInput.checked;
    }

    var progressInput = document.getElementById("claim_progress");
    if(progressInput && (!previous || progressInput.value !== previous.progress)) {
        body.progress = progressInput.value;
    }

    var noteInput = document.getElementById("claim_note");
    if(noteInput && (!previous || noteInput.value.trim() !== previous.note)) {
        body.note = noteInput.value;
    }

    var shareInput = document.getElementById("claim_share");
    var shareText = shareInput.value.trim();
    var hadShare = previous && typeof previous.share === "number";
    if(shareText === "") {
        if(!shareInput.validity.valid) {
            showClaimDialogError(t("Write your share as a number, such as 250."));
            shareInput.focus();
            return false;
        } else if(hadShare) {
            body.clear_contribution = true;
        }
    } else {
        var share = parseFloat(shareText);
        if(isNaN(share) || share < 0) {
            showClaimDialogError(t("Your share must be zero or more."));
            shareInput.focus();
            return false;
        }
        if(!previous || share !== previous.share) {
            body.contribution = share;
        }
    }
    return true;
}

// Puts the focus on the field an API error names, if the dialog has it.
function focusClaimField(field) {
    var ids = {"quantity": "claim_quantity", "note": "claim_note", "contribution": "claim_share"};
    var input = ids[field] ? document.getElementById(ids[field]) : null;
    if(input) {
        input.focus();
    }
}

// Sends a claim dialog's request to /auth/wishes/:id<path>. Errors stay in
// the open dialog; onDone(result) runs on success.
function sendClaimDialog(method, wishID, path, body, onDone) {
    var submit = document.getElementById("claim-dialog-submit");
    if(submit && submit.disabled) {
        return false;
    }
    if(submit) {
        submit.disabled = true;
    }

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
            if(submit) {
                submit.disabled = false;
            }
            return;
        }

        if(result.error) {
            showClaimDialogError(translateAPIMessage(result.error));
            if(submit) {
                submit.disabled = false;
            }
            focusClaimField(result.field);
        } else {
            onDone(result);
        }
    };
    xhttp.withCredentials = true;
    xhttp.open(method, api_url + "auth/wishes/" + wishID + path);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(JSON.stringify(body));
    return false;
}

// How many units of a wish no claim covers yet, as the claims on it say.
function claimUnitsLeft(wish) {
    var quantity = wish.quantity ? wish.quantity : 1;
    var claimed = 0;
    var claims = wish.wishclaim ? wish.wishclaim : [];
    for(var i = 0; i < claims.length; i++) {
        claimed += claims[i].quantity ? claims[i].quantity : 1;
    }
    return Math.max(quantity - claimed, 0);
}

// Opens "Your claim" for a claim as GET /wishes/:id/claim or GET /claims
// returns it. options.onSaved(claim) runs once it is saved, with the claim as
// the API returns it then, and options.onLeft(result) once the user has
// unclaimed or left, with the API's answer. options.wishlistID is the
// wishlist to unclaim through, whose wishes that answer lists; left out, the
// server picks one.
function openClaimDialog(entry, userID, options) {
    var wish = entry.wish;
    var claim = ownClaimOf(entry);
    if(!claim) {
        return false;
    }
    if(typeof wish.currency === "string") {
        currency = wish.currency;
        currency_padding = wish.currency_padding;
        currency_left = wish.currency_left;
    }
    var quantity = wish.quantity ? wish.quantity : 1;
    var organizer = claim.user.id === userID;
    var share = claimContributionOf(claim, userID);
    var settings = organizer ? {units: claim.quantity, most: quantity > 1 ? claim.quantity + claimUnitsLeft(wish) : 1, open: !!claim.open_to_join} : null;
    claimDialog = {
        entry: entry,
        userID: userID,
        options: options,
        previous: {
            units: claim.quantity,
            open: !!claim.open_to_join,
            progress: claim.plan.progress,
            note: claim.plan.note,
            share: share
        }
    };
    var recipient = wish.owner_id.first_name + " " + wish.owner_id.last_name;

    var html = `<form action="" class="claim-dialog" ${onSubmit('saveClaimDialog')}>`;
    html += `<div class="title-two wish-form-title">${t("Your claim")}</div>`;
    html += `<p class="text-body claim-dialog-intro">${escapeHTML(t("“{name}” for {recipient}.", {name: wish.name, recipient: recipient}) + " " + claimSentence(claim, quantity, userID))}</p>`;

    if(settings) {
        html += claimSettingsHTML(settings);
    }

    html += `<div class="form-label" id="claim-progress-label">${t("Progress")}</div>`;
    html += `<div class="button-grouping claim-progress-track" role="group" aria-labelledby="claim-progress-label">`;
    for(var i = 0; i < CLAIM_PROGRESS_STEPS.length; i++) {
        var step = CLAIM_PROGRESS_STEPS[i];
        var border = i < CLAIM_PROGRESS_STEPS.length - 1 ? " button-grouping-part-border" : "";
        html += `<button type="button" class="button-grouping-part${border}" id="claim-progress-${step}" aria-pressed="false" ${onClick('chooseClaimProgress', step)}>${escapeHTML(progressLabel(step))}</button>`;
    }
    html += `</div>`;
    html += `<input type="hidden" id="claim_progress" value="${escapeHTML(claim.plan.progress)}">`;

    html += claimNoteHTML(claim.plan.note);
    html += claimShareHTML(share);
    html += claimSharesHTML(wish, claim, userID);
    html += claimDialogButtonsHTML(t("Save"));
    html += `</form>`;

    html += `<div class="claim-dialog-leave">`;
    html += `<button type="button" class="button-danger" ${onClick('leaveClaimDialog')}>${organizer ? t("Unclaim") : t("Leave this claim")}</button>`;
    html += `</div>`;

    toggleModal(html);
    chooseClaimProgress(claim.plan.progress);
    return false;
}

// Who pays what toward a claim, and how much of the gift's price that covers
// when it has one. Only shown when there is more than the caller to list or a
// price to cover.
function claimSharesHTML(wish, claim, userID) {
    var contributions = claim.plan.contributions ? claim.plan.contributions : [];
    var total = typeof wish.price === "number" && wish.price > 0 ? wish.price * claim.quantity : 0;
    if(contributions.length < 2 && total === 0) {
        return "";
    }

    var covered = 0;
    var html = `<div class="form-label" id="claim-shares-label">${t("Who pays what")}</div>`;
    html += `<ul class="claim-shares" aria-labelledby="claim-shares-label">`;
    for(var i = 0; i < contributions.length; i++) {
        var person = contributions[i];
        var name = person.user.id === userID ? t("You") : claimPersonName(person.user);
        html += `<li class="claim-shares-row"><span>${escapeHTML(name)}</span>`;
        if(typeof person.amount === "number") {
            covered += person.amount;
            html += `<span class="wish-price">${escapeHTML(plainPrice(person.amount))}</span>`;
        } else {
            html += `<span class="claim-shares-unset">${t("Not set")}</span>`;
        }
        html += `</li>`;
    }
    html += `</ul>`;
    if(total > 0) {
        html += `<p class="form-hint">${escapeHTML(t("{covered} of {total} covered.", {covered: plainPrice(covered), total: plainPrice(total)}))}</p>`;
    }
    return html;
}

// Marks a step of the progress track as the claim's progress: it and the
// steps before it read as reached, so the control reads as one track.
function chooseClaimProgress(progress) {
    var chosen = CLAIM_PROGRESS_STEPS.indexOf(progress);
    if(chosen < 0) {
        chosen = 0;
    }
    for(var i = 0; i < CLAIM_PROGRESS_STEPS.length; i++) {
        var button = document.getElementById("claim-progress-" + CLAIM_PROGRESS_STEPS[i]);
        if(!button) {
            continue;
        }
        button.classList.toggle("claim-progress-reached", i < chosen);
        button.classList.toggle("claim-progress-current", i == chosen);
        button.setAttribute("aria-pressed", i == chosen ? "true" : "false");
    }
    document.getElementById("claim_progress").value = CLAIM_PROGRESS_STEPS[chosen];
}

// Saves "Your claim": the claim's settings and its plan in one request, so
// either all of it is saved or none of it is.
function saveClaimDialog() {
    if(!claimDialog) {
        return false;
    }
    var body = {};
    if(!readClaimFields(body, claimDialog.previous)) {
        return false;
    }
    if(Object.keys(body).length === 0) {
        toggleModal(false);
        return false;
    }
    var dialog = claimDialog;
    return sendClaimDialog("PATCH", dialog.entry.wish.id, "/claim/plan", body, function(result) {
        toggleModal(false);
        success(translateAPIMessage(result.message));
        dialog.options.onSaved(result.claim);
    });
}

// Unclaims the wish (the organizer) or leaves the claim (anyone else on it),
// after asking.
function leaveClaimDialog() {
    if(!claimDialog) {
        return false;
    }
    var dialog = claimDialog;
    var organizer = ownClaimOf(dialog.entry).user.id === dialog.userID;
    var question = organizer ? t("Unclaim “{name}”?", {name: dialog.entry.wish.name}) : t("Leave the claim on “{name}”?", {name: dialog.entry.wish.name});
    if(!confirm(question)) {
        return false;
    }
    var body = {};
    if(dialog.options.wishlistID) {
        body.wishlist_id = dialog.options.wishlistID;
    }
    return sendClaimDialog("POST", dialog.entry.wish.id, "/claim/leave", body, function(result) {
        toggleModal(false);
        success(translateAPIMessage(result.message));
        dialog.options.onLeft(result);
    });
}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    chooseClaimProgress,
    saveClaimDialog,
    leaveClaimDialog
});
