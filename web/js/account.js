function load_page(result) {

    var mfa_enrollment_required = false;

    if(result !== false) {

        try {

            var login_data = JSON.parse(result);

            var email = login_data.data.email
            var first_name = login_data.data.first_name
            var last_name = login_data.data.last_name
            var user_id = login_data.data.id
            var userLanguage = login_data.data.language || "";
            if(!isAvailableLanguage(userLanguage)) {
                // A language with no catalog any more is the server's default.
                userLanguage = "";
            }
            admin = login_data.data.admin;
            mfa_enrollment_required = login_data.mfa_enrollment_required === true;
        } catch {
            var email = ""
            var first_name = ""
            var last_name = ""
            var user_id = 0;
            var userLanguage = "";
            admin = false;
        }

        showAdminMenu(admin)

    } else {
        var email = ""
        var first_name = ""
        var last_name = ""
        var user_id = 0;
        var userLanguage = "";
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
                <div class="" id="front-page">
                    
                    <div class="module">

                        <div class="user-active-profile-photo">
                            <img style="width: 100%; height: 100%;" class="user-active-profile-photo-img" id="user-active-profile-photo-img" src="/assets/loading.svg">
                        </div>

                        <b><p id="user_name" style="font-size: 1.25em;"></p></b>
                        <p id="join_date" style=""></p>
                        <p id="user_admin" style=""></p>

                        <div class="module color-invert" id="" style="">
                            <hr>
                        </div>
                    
                        <div id="oidc-account-note" class="alert alert-info" style="display:none; margin: 0 1em 1em 1em;"></div>

                        <form action="" class="icon-border" style="margin: 0 1em;" data-on-submit="send_update">

                            <label id="form-input-icon" for="email"></label>
                            <input type="email" name="email" id="email" placeholder="${t("Email")}" value="" required/>

                            <div id="credential-section">
                                <input class="clickable" data-on-click="change_password_toggle" style="margin-top: 2em;" type="checkbox" id="password-toggle" name="password-toggle" value="confirm" >
                                <label for="password-toggle" class="clickable">${t("Change my password.")}</label><br>

                                <div id="change-password-box" style="display:none;">

                                    <label id="form-input-icon" for="password"></label>
                                    <input type="password" name="password" id="password" placeholder="${t("New password")}" />

                                    <label id="form-input-icon" for="password_repeat"></label>
                                    <input type="password" name="password_repeat" id="password_repeat" placeholder="${t("Repeat the password")}" />

                                </div>
                            </div>

                            <label id="form-input-icon" for="new_profile_image" style="margin-top: 2em;">${t("Replace profile image:")}</label>
                            <input type="file" name="new_profile_image" id="new_profile_image" placeholder="" value="" accept="image/png, image/jpeg" />

                            <div id="password-original-section">
                                <label id="form-input-icon" for="password_original"></label>
                                <input type="password" name="password_original" id="password_original" placeholder="${t("Your current password")}" required />
                            </div>

                            <button id="update-button" style="margin-top: 2em;" type="submit" href="/">${t("Update account")}</button>

                        </form>

                    </div>

                    <div class="module" id="language-module">

                        <div class="module color-invert" id="" style="">
                            <hr>
                        </div>

                        <b><p style="font-size: 1.25em;">${t("Language")}</p></b>
                        <p style="margin: 0 1em;">${t("The language of the pages and of the e-mails you receive, on every device you sign in on.")}</p>

                        <div style="margin: 1em;">
                            <select id="language-select" aria-label="${t("Language")}" data-saved="${escapeHTML(userLanguage)}" ${onChange("saveUserLanguage")}>
                                ${languageOptionsHTML(userLanguage, t("Server default ({language})", {language: languageName(I18N_DEFAULT_LANGUAGE)}))}
                            </select>
                        </div>

                    </div>

                    <div class="module" id="mfa-module">

                        <div class="module color-invert" id="" style="">
                            <hr>
                        </div>

                        <b><p style="font-size: 1.25em;">${t("Two-factor authentication")}</p></b>
                        <p id="mfa-status" style="margin: 0 1em;">...</p>

                        <div id="mfa-action" style="margin: 1em;"></div>

                    </div>

                    <div class="module" id="sessions-module">

                        <div class="module color-invert" id="" style="">
                            <hr>
                        </div>

                        <b><p style="font-size: 1.25em;">${t("Sessions")}</p></b>
                        <p style="margin: 0 1em;">${t("Signed in on another device you no longer use? Sign out everywhere.")}</p>

                        <div style="margin: 1em;">
                            <button type="button" style="padding: 0.75em 1em;" data-on-click="logoutAllDevices">${t("Sign out of all devices")}</button>
                        </div>

                    </div>

                    <div class="module" id="connected-apps-module">

                        <div class="module color-invert" id="" style="">
                            <hr>
                        </div>

                        <b><p style="font-size: 1.25em;">${t("Connected apps")}</p></b>
                        <p style="margin: 0 1em;">${t("Apps you've allowed to access your account.")}</p>

                        <div id="connected-apps-list" style="margin: 1em;"></div>

                    </div>

                </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = t("Your very own page...");
    clearResponse();

    if(result !== false) {
        showLoggedInMenu();

        if(mfa_enrollment_required) {
            // Under enforcement the rest of the API is blocked until the user
            // enrolls, so skip the profile calls (they would 403) and take the
            // user straight to enrollment.
            error(t("Your administrator requires two-factor authentication. Please set it up to continue."));
            document.getElementById("mfa-status").innerHTML = t("Required by your administrator, but not yet set up.");
            mfaEnroll();
        } else {
            GetUserData(user_id);
            GetProfileImage(user_id);
            getConnectedApps();
        }
    } else {
        showLoggedOutMenu();
        invalid_session();
    }
}

// Escape untrusted strings (e.g. an app's registered name) before injecting.
function escapeAccount(value) {
    return String(value)
        .replace(/&/g, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;")
        .replace(/"/g, "&quot;")
        .replace(/'/g, "&#39;");
}

// Load the third-party apps the user has authorized.
function getConnectedApps() {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e + ' - Response: ' + this.responseText);
                return;
            }
            if(result.error) {
                return;
            }
            placeConnectedApps(result.apps);
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/connected-apps");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

function placeConnectedApps(apps) {
    var container = document.getElementById("connected-apps-list");
    if(!container) {
        return;
    }
    if(!apps || apps.length === 0) {
        container.innerHTML = `<p style="font-size: 0.9em;">${t("No apps connected.")}</p>`;
        return;
    }

    var html = "";
    for(var i = 0; i < apps.length; i++) {
        var app = apps[i];
        var scopeItems = "";
        for(var j = 0; j < app.scopes.length; j++) {
            scopeItems += `<li>${escapeAccount(translateAPIMessage(app.scopes[j].description))}</li>`;
        }
        html += `
            <div style="border: 1px solid; border-radius: 0.5em; padding: 0.75em; margin-bottom: 0.5em; text-align: left;">
                <b>${escapeAccount(app.client_name)}</b>
                <ul style="margin: 0.4em 0; padding-left: 1.2em; font-size: 0.85em;">${scopeItems}</ul>
                <button type="button" style="padding: 0.5em 1em;" ${onClick('revokeConnectedApp', String(escapeAccount(app.client_id)))}>${t("Disconnect")}</button>
            </div>
        `;
    }
    container.innerHTML = html;
}

function revokeConnectedApp(clientID) {
    if(!confirm(t("Disconnect this app? It will lose access to your account."))) {
        return;
    }

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e + ' - Response: ' + this.responseText);
                error(t("Could not reach API."));
                return;
            }
            if(result.error) {
                error(translateAPIMessage(result.error));
            } else {
                success(translateAPIMessage(result.message));
                getConnectedApps();
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("delete", api_url + "auth/connected-apps/" + clientID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

// Render the two-factor section based on whether MFA is currently enabled.
function renderMFASection(enabled) {
    var statusEl = document.getElementById("mfa-status");
    var actionEl = document.getElementById("mfa-action");
    if(!statusEl || !actionEl) {
        return;
    }

    if(enabled) {
        statusEl.innerHTML = t("Enabled. Your account is protected by an authenticator app.");
        actionEl.innerHTML = `
            <button id="mfa-disable-button" data-on-click="renderMFADisable" type="button" style="padding: 0.75em 1em;">${t("Disable two-factor authentication")}</button>
        `;
    } else {
        statusEl.innerHTML = t("Disabled. Add an authenticator app for extra protection.");
        actionEl.innerHTML = `
            <button id="mfa-enable-button" data-on-click="mfaEnroll" type="button" style="padding: 0.75em 1em;">${t("Enable two-factor authentication")}</button>
        `;
    }
}

// Begin enrollment: request a secret and show the activation form.
function mfaEnroll() {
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
                renderMFAActivate(result.secret, result.otpauth_url, result.qr_code);
            }
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "open/users/mfa/enroll");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

// Show the QR code, manual secret, and a form to confirm the first code.
function renderMFAActivate(secret, otpauthURL, qrCode) {
    var actionEl = document.getElementById("mfa-action");
    if(!actionEl) {
        return;
    }

    var qrHTML = "";
    if(qrCode) {
        qrHTML = `<img src="${qrCode}" alt="${t("Scan this QR code with your authenticator app")}" style="width: 12em; height: 12em; max-width: 100%; margin: 0.5em auto; display: block; image-rendering: pixelated;">`;
    }

    actionEl.innerHTML = `
        <p style="margin-bottom: 0.5em;">${t("1. Scan this QR code with your authenticator app:")}</p>
        ${qrHTML}
        <p style="margin: 0.5em 0; font-size: 0.85em;">${t("Can't scan it? Enter this key manually:")}</p>
        <p style="font-family: monospace; word-break: break-all; font-size: 1.1em;" id="mfa-secret">${secret}</p>
        <p style="word-break: break-all; font-size: 0.8em;"><a href="${otpauthURL}">${t("Open in authenticator app")}</a></p>

        <form action="" class="icon-border" style="margin-top: 1em;" data-on-submit="mfaActivate">
            <p style="margin-bottom: 0.5em;">${t("2. Enter the 6-digit code to confirm:")}</p>
            <label id="form-input-icon" for="mfa_activate_code"></label>
            <input type="text" name="mfa_activate_code" id="mfa_activate_code" placeholder="${t("6-digit code")}" autocomplete="one-time-code" inputmode="numeric" required/>
            <button id="mfa-activate-button" type="submit" style="padding: 0.75em 1em;">${t("Confirm and enable")}</button>
        </form>

        <p style="margin-top: 0.5em; font-size: 0.8em; cursor: pointer;"><a data-on-click="renderMFASection" data-click-args="[false]">${t("Cancel")}</a></p>
    `;
}

// Confirm the code, enabling MFA and revealing recovery codes.
function mfaActivate() {
    var code = document.getElementById("mfa_activate_code").value;

    var form_data = JSON.stringify({ "code" : code });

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
                try {
                    document.getElementById("mfa_activate_code").value = "";
                } catch(e) {
                    console.log(e)
                }
            } else {
                success(translateAPIMessage(result.message));
                if(result.recovery_codes && result.recovery_codes.length) {
                    document.getElementById("mfa-status").innerHTML = t("Enabled. Save your recovery codes below.");
                    showRecoveryCodes(result.recovery_codes);
                } else {
                    // Recovery codes are disabled by the administrator.
                    renderMFASection(true);
                }
            }
        } else {
            info(t("Enabling two-factor authentication..."));
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "open/users/mfa/activate");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

// Display the one-time recovery codes. These are only shown once.
function showRecoveryCodes(codes) {
    var actionEl = document.getElementById("mfa-action");
    if(!actionEl) {
        return;
    }

    var codesHTML = "";
    if(codes && codes.length) {
        for(var i = 0; i < codes.length; i++) {
            codesHTML += `<div style="font-family: monospace; font-size: 1.05em;">${codes[i]}</div>`;
        }
    }

    actionEl.innerHTML = `
        <p style="margin-bottom: 0.5em;"><b>${t("Save these recovery codes.")}</b> ${t("Each can be used once if you lose access to your authenticator. They won't be shown again.")}</p>
        <div id="mfa-recovery-codes" style="margin: 0.5em auto; padding: 0.5em; border: 1px solid; max-width: 14em; text-align: center;">
            ${codesHTML}
        </div>
        <br>
        <button type="button" data-on-click="renderMFASection" data-click-args="[true]" style="padding: 0.75em 1em;">${t("I've saved my codes")}</button>
    `;
}

// Show the form required to turn MFA off.
function renderMFADisable() {
    var actionEl = document.getElementById("mfa-action");
    if(!actionEl) {
        return;
    }

    actionEl.innerHTML = `
        <form action="" class="icon-border" data-on-submit="mfaDisable">
            <p style="margin-bottom: 0.5em;">${t("Confirm your password and a current code to disable two-factor authentication.")}</p>

            <label id="form-input-icon" for="mfa_disable_password"></label>
            <input type="password" name="mfa_disable_password" id="mfa_disable_password" placeholder="${t("Your current password")}" required/>

            <label id="form-input-icon" for="mfa_disable_code"></label>
            <input type="text" name="mfa_disable_code" id="mfa_disable_code" placeholder="${t("Authenticator or recovery code")}" autocomplete="one-time-code" required/>

            <button id="mfa-disable-confirm-button" type="submit" style="padding: 0.75em 1em;">${t("Disable")}</button>
        </form>

        <p style="margin-top: 0.5em; font-size: 0.8em; cursor: pointer;"><a data-on-click="renderMFASection" data-click-args="[true]">${t("Cancel")}</a></p>
    `;
}

// Send the disable request.
function mfaDisable() {
    var password = document.getElementById("mfa_disable_password").value;
    var code = document.getElementById("mfa_disable_code").value;

    var form_data = JSON.stringify({ "password" : password, "code" : code });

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
                success(translateAPIMessage(result.message));
                renderMFASection(false);
            }
        } else {
            info(t("Disabling two-factor authentication..."));
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/users/mfa/disable");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
}

// Revoke every session for the current user and return to login.
function logoutAllDevices() {
    if(!confirm(t("Sign out of all devices? You'll need to log in again everywhere."))) {
        return;
    }

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            clearAccessToken();
            window.location.href = '/login';
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/tokens/logout-all");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

function change_password_toggle() {

    var check_box = document.getElementById("password-toggle").checked;
    var password_box = document.getElementById("change-password-box")

    if(check_box) {
        password_box.style.display = "inline-block"
    } else {
        password_box.style.display = "none"
    }

}

function send_update() {

    var email = document.getElementById("email").value;
    var password = document.getElementById("password").value;
    var password_repeat = document.getElementById("password_repeat").value;
    var password_original = document.getElementById("password_original").value;
    var new_profile_image = document.getElementById('new_profile_image').files[0];

    if(new_profile_image) {

        if(new_profile_image.size > 10000000) {
            error(t("Image exceeds 10MB size limit."))
            return;
        }

        new_profile_image = get_base64(new_profile_image);
        
        new_profile_image.then(function(result) {

            var form_obj = { 
                "email" : email,
                "password" : password,
                "password_repeat": password_repeat,
                "profile_image": result,
                "password_original": password_original
            };

            var form_data = JSON.stringify(form_obj);

            document.getElementById("user-active-profile-photo-img").src = 'assets/loading.svg';

            send_update_two(form_data);
        
        });

    } else {

        var form_obj = { 
            "email" : email,
            "password" : password,
            "password_repeat": password_repeat,
            "password_original": password_original,
            "profile_image": ""
        };

        var form_data = JSON.stringify(form_obj);
    
        send_update_two(form_data);
    }

}

function send_update_two(form_data) {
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

                success(translateAPIMessage(result.message));

                if(result.verified) {
                    location.reload();
                } else {
                    location.href = './';
                }
                
            }

        } else {
            info(t("Updating account..."));
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/users/update");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;

}

function GetProfileImage(userID) {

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

                PlaceProfileImage(result.image)
                
            }

        } else {
            // info("Loading week...");
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/users/" + userID + "/image");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();

    return;

}

function PlaceProfileImage(imageBase64) {

    document.getElementById("user-active-profile-photo-img").src = imageBase64

}

function GetUserData(userID) {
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

                PlaceUserData(result.user)
                
            }

        } else {
            // info("Loading week...");
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/users/" + userID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();

    return;
}

function PlaceUserData(user_object) {
    document.getElementById("user_name").innerHTML = user_object.first_name + " " + user_object.last_name
    document.getElementById("email").value = user_object.email

    // parse date object
    try {
        var date = new Date(Date.parse(user_object.created_at));
        var date_string = GetDateString(date)
    } catch(e) {
        var date_string = t("Error")
        console.log("Join date error: " + e)
    }

    document.getElementById("join_date").innerHTML = t("Joined: {date}", {date: date_string})

    if(user_object.admin) {
        var admin_string = t("Yes")
    } else {
        var admin_string = t("No")
    }

    document.getElementById("user_admin").innerHTML = t("Administrator: {answer}", {answer: admin_string})

    if(user_object.auth_source === 'oidc') {
        // OIDC accounts have no local password and no local MFA; those are managed
        // by the identity provider. Hide the credential controls so the form only
        // updates the profile image.
        applyOIDCAccountUI();
    } else if(!LOCAL_LOGIN_ENABLED) {
        // A local account on an OIDC-only instance: its password can't be used to
        // log in any more, so changing it (or its MFA) would be pointless.
        applyLocalLoginDisabledAccountUI();
    } else {
        // Reflect the current two-factor state for local accounts.
        renderMFASection(user_object.mfa_enabled === true)
    }
}

// Adjust the account page for an OIDC-only user: hide password/email editing and
// the local MFA section, and drop the "required" flags so the profile form can
// still be submitted (for the profile image).
function applyOIDCAccountUI() {
    var providerName = escapeHTML(OIDC_PROVIDER_NAME);
    showAccountNote(t("You sign in with {provider}. Your email, password and two-factor authentication are managed there, so they can't be changed here.", {provider: "<b>" + providerName + "</b>"}));

    var credentialSection = document.getElementById("credential-section");
    if(credentialSection) {
        credentialSection.style.display = "none";
    }

    var passwordOriginalSection = document.getElementById("password-original-section");
    if(passwordOriginalSection) {
        passwordOriginalSection.style.display = "none";
    }

    // Hidden required fields would otherwise block form submission.
    try { document.getElementById("password_original").required = false; } catch(e) { console.log(e); }
    try {
        var emailField = document.getElementById("email");
        emailField.required = false;
        emailField.readOnly = true;
    } catch(e) { console.log(e); }

    // Local MFA is not applicable to OIDC accounts.
    showMFAManagedByProvider();
}

// Adjust the account page for a local account on an OIDC-only instance: the
// password no longer logs in, so hide password/MFA changes. The current
// password is still asked for to confirm profile changes.
function applyLocalLoginDisabledAccountUI() {
    var providerName = escapeHTML(OIDC_PROVIDER_NAME);
    showAccountNote(t("Password login is turned off on this server; you sign in with {provider}. Two-factor authentication is managed there. Your current password is still needed to save changes here.", {provider: "<b>" + providerName + "</b>"}));

    var credentialSection = document.getElementById("credential-section");
    if(credentialSection) {
        credentialSection.style.display = "none";
    }

    showMFAManagedByProvider();
}

function showAccountNote(html) {
    var note = document.getElementById("oidc-account-note");
    if(note) {
        note.style.display = "block";
        note.innerHTML = html;
    }
}

function showMFAManagedByProvider() {
    var mfaStatus = document.getElementById("mfa-status");
    var mfaAction = document.getElementById("mfa-action");
    if(mfaStatus) {
        mfaStatus.innerHTML = t("Managed by {provider}.", {provider: escapeHTML(OIDC_PROVIDER_NAME)});
    }
    if(mfaAction) {
        mfaAction.innerHTML = "";
    }
}

// Save the language picked on this page in the user's account, then show the
// page in it. The empty choice goes back to the server's default. If saving
// fails, the picker goes back to the language that is saved.
function saveUserLanguage() {
    var select = this;
    var language = select.value;
    var failed = function(message) {
        select.value = select.getAttribute("data-saved") || "";
        error(message);
    };
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            var result;
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e + ' - Response: ' + this.responseText);
                failed(t("Could not reach API."));
                return;
            }
            if(result.error) {
                failed(translateAPIMessage(result.error));
                return;
            }
            switchLanguage(result.language, true);
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/users/language");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(JSON.stringify({language: language}));
}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    saveUserLanguage,
    revokeConnectedApp,
    renderMFASection,
    mfaEnroll,
    mfaActivate,
    renderMFADisable,
    mfaDisable,
    logoutAllDevices,
    change_password_toggle,
    send_update,
    GetUserData,
});
