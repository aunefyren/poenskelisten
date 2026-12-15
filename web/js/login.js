function load_page(result) {

    // Drop any in-memory access token: these pages render the logged-out view.
    clearAccessToken();

    var html = `
        <div class="" id="forside">

            <div class="module" id="action">
            </div>

            <div class="module" id="change_action">
            </div>

            <div class="module" id="language-choice">
            </div>

        </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById("language-choice").innerHTML = languagePickerHTML();
    document.getElementById('card-header').innerHTML = t("What's the password?");
    clearResponse();

    var reset_mode = false;
    var reset_code = "";
    var errorMessage = "";
    try {
        // Get parameters from URL string
        var url_string = window.location.href
        var url = new URL(url_string);

        var reset_code = url.searchParams.get("reset_code");
        if(reset_code !== null) {
            reset_mode = true;
        }

        // The error can come from a hand-written link (?error=<b>x</b>), so it
        // is escaped where it is shown, not trusted as markup.
        var errorMessage = url.searchParams.get("error");
    } catch(e) {
        reset_mode = false;
        reset_code = ""
    }

    showLoggedOutMenu();

    // The MFA step lives on its own URL (see goToMfaStep) so it's reached by
    // a real navigation rather than a DOM swap - password managers only
    // reliably offer one-time-code autofill across an actual page load. The
    // challenge token can't travel in the URL like reset_code does without
    // leaking into browser history, so it rides in sessionStorage instead.
    var mfaToken = null;
    if(window.location.pathname === "/login/mfa") {
        try {
            mfaToken = sessionStorage.getItem("mfa_token");
        } catch(e) {
            mfaToken = null;
        }
        if(!mfaToken) {
            // Nothing to resume (e.g. a hard refresh lost the token); fall
            // back to the normal login form and drop the URL back to /login.
            history.replaceState(null, "", "/login");
        }
    }

    if(!LOCAL_LOGIN_ENABLED) {
        // OIDC-only instance: password reset and the password-MFA step don't
        // exist here (the API refuses them), so always show the SSO login.
        if(window.location.pathname !== "/login") {
            history.replaceState(null, "", "/login");
        }
        clearResponse();
        action_login();
        if(errorMessage) {
            error(escapeHTML(translateAPIMessage(errorMessage)));
        }
    } else if(mfaToken) {
        clearResponse();
        action_mfa(mfaToken);
    } else if(reset_mode) {
        clearResponse();
        checkResetCode(reset_code);
    } else {
        clearResponse();
        action_login();
        if(errorMessage) {
            error(escapeHTML(translateAPIMessage(errorMessage)));
        }
    }
}

function action_login() {
    if(!LOCAL_LOGIN_ENABLED) {
        action_login_oidc_only();
        return;
    }

    try {
        var email = document.getElementById("email").value;
    } catch(e) {
        var email = "";
    }

    var html = `
    <div class="title">
        ${t("Log in")}
    </div>

    <div class="text-body">
        ${t("To make a wish you need to login...")}
    </div>

    <br>
    <br>

    <div class="action-block">
        <form action="" class="icon-border" data-on-submit="send_log_in">

            <label id="form-input-icon" for="email"></label>
            <input type="email" name="email" id="email" value="` + email + `" placeholder="${t("Email")}" required/>

            <label id="form-input-icon" for="password"></label>
            <input type="password" name="password" id="password" placeholder="${t("Password")}" required/>

            <button id="log-in-button" type="submit" href="/">${t("Log in")}</button>

        </form>

        <div id="oidc-login" style="margin-top: 1em;"></div>
    </div>
    `;

    var html2 = `
    <a style="font-size:0.75em;cursor:pointer;" data-on-click="action_newpassword">${t("I forgot my password!")}</i>
    `;

    document.getElementById("action").innerHTML = html;
    document.getElementById("change_action").innerHTML = html2;

    renderOIDCLoginOption();
}

// Login view for an OIDC-only instance: no password form, no reset link, just
// the single sign-on button.
function action_login_oidc_only() {
    var providerName = escapeHTML(OIDC_PROVIDER_NAME);

    document.getElementById('card-header').innerHTML = t("Welcome!");
    document.getElementById("action").innerHTML = `
    <div class="title">
        ${t("Log in")}
    </div>

    <div class="text-body">
        ${t("This server uses {provider} for sign-in.", {provider: providerName})}
    </div>

    <br>
    <br>

    <div class="action-block">
        <button type="button" id="log-in-button" ${onClick('startOIDCLogin')}>${t("Log in with {provider}", {provider: providerName})}</button>
    </div>
    `;
    document.getElementById("change_action").innerHTML = "";
}

// Start single sign-on on external_url (see OIDC_LOGIN_URL). navigateTo only
// takes same-origin paths, which is right for values from the API but not for
// this one, so the server-rendered URL gets its own action instead of a
// loosened navigateTo.
function startOIDCLogin() {
    window.location.href = OIDC_LOGIN_URL;
}

// Fetch the public OIDC config and, if single sign-on is enabled, show a button
// that starts the flow. Runs quietly: any failure just leaves password login.
function renderOIDCLoginOption() {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            var result;
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log("Failed to parse OIDC config. Error: " + e);
                return;
            }

            var container = document.getElementById("oidc-login");
            if(!container || !result.enabled) {
                return;
            }

            var providerName = escapeHTML(result.provider_name || t("single sign-on"));
            container.innerHTML = `
                <div class="text-body" style="font-size: 0.8em; margin-bottom: 0.5em;">${t("or")}</div>
                <button type="button" style="padding: 0.75em 1em;" ${onClick('startOIDCLogin')}>${t("Log in with {provider}", {provider: providerName})}</button>
            `;
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "open/oidc/config");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.send();
    return;
}

function action_newpassword() {

    try {
        var email = document.getElementById("email").value;
    } catch(e) {
        var email = "";
    }

    var html = `
    <div class="title">
        ${t("Reset password")}
    </div>

    <div class="text-body">
        ${t("It's okay to forget.")}
    </div>

    <br>
    <br>

    <div class="action-block">
        <form action="" class="icon-border" data-on-submit="reset_password_request">

            <label id="form-input-icon" for="email"></label>
            <input type="email" name="email" id="email" value="` + email + `" placeholder="${t("Email")}" required/>

            <button id="reset-button" type="submit" href="/">${t("Reset password")}</button>

        </form>
    </div>
    `;

    var html2 = `
    <a style="font-size:0.75em;cursor:pointer;" data-on-click="action_login">${t("Log in!")}</i>
    `;

    document.getElementById("action").innerHTML = html;
    document.getElementById("change_action").innerHTML = html2;

}

function action_resetpassword(reset_code) {

    clearResponse();

    var html = `
    <div class="title">
        ${t("Change password")}
    </div>

    <div class="text-body">
        ${t("Pick something you'll remember this time.")}
    </div>

    <br>
    <br>

    <div class="action-block">
        <form action="" class="icon-border" data-on-submit="reset_password">

            <label id="form-input-icon" for="password"></label>
            <input type="password" name="password" id="password" placeholder="${t("New password")}" />

            <label id="form-input-icon" for="password_repeat"></label>
            <input type="password" name="password_repeat" id="password_repeat" placeholder="${t("Repeat the password")}" />

            <input type="hidden" name="reset_code" id="reset_code" value="` + escapeHTML(reset_code) + `" />

            <button id="reset-button" type="submit" href="/">${t("Change password")}</button>

        </form>
    </div>
    `;

    var html2 = `
    <a style="font-size:0.75em;cursor:pointer;" data-on-click="action_login">${t("Log in!")}</i>
    `;

    document.getElementById("action").innerHTML = html;
    document.getElementById("change_action").innerHTML = html2;

}

function send_log_in(){

    var user_email = document.getElementById("email").value;
    var user_password = document.getElementById("password").value;

    var form_obj = { 
        "email" : user_email,
        "password" : user_password
    };

    var form_data = JSON.stringify(form_obj);

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error(t("Could not reach API."));
                clear_data();
                return;
            }
            
            if(result.error) {

                error(translateAPIMessage(result.error));
                clear_data();

            } else if(result.mfa_required) {

                // Password accepted, but a second factor is required. Navigate
                // to the dedicated MFA page carrying the short-lived challenge
                // token, instead of swapping the form in on this page.
                clear_data();
                goToMfaStep(result.mfa_token);

            } else {

                // The browser is now logged in at the authorization server; resume
                // the OAuth flow (or go home) to obtain tokens.
                clear_data();
                disable_login_button();
                redirectAfterLogin();

            }

        } else {
            info(t("Logging in..."));
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "open/tokens/register");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.send(form_data);
    return false;
}

// Stores the challenge token and sends the browser to /login/mfa. A real
// navigation is what actually gets Bitwarden (and most password managers) to
// re-inject their content script and offer one-time-code autofill on the new
// field - a client-side DOM swap on the same URL isn't enough.
function goToMfaStep(mfaToken) {
    try {
        sessionStorage.setItem("mfa_token", mfaToken);
    } catch(e) {
        console.log(e);
    }

    var target = new URL(window.location.origin + "/login/mfa");
    try {
        var next = new URL(window.location.href).searchParams.get("next");
        // Only a same-origin next survives to the MFA step; see redirectAfterLogin.
        if(next && localPath(next) !== null) {
            target.searchParams.set("next", next);
        }
    } catch(e) {
        console.log(e);
    }

    window.location.href = target.toString();
}

function backToLogin() {
    try {
        sessionStorage.removeItem("mfa_token");
    } catch(e) {
        console.log(e);
    }
    window.location.href = "/login";
}

function action_mfa(mfaToken) {

    clearResponse();

    var html = `
    <div class="title">
        ${t("Two-factor authentication")}
    </div>

    <div class="text-body">
        ${t("Enter the code from your authenticator app. You can also use one of your recovery codes.")}
    </div>

    <br>
    <br>

    <div class="action-block">
        <form action="" class="icon-border" data-on-submit="send_mfa_code">

            <label id="form-input-icon" for="mfa_code"></label>
            <input type="text" name="totp" id="mfa_code" placeholder="${t("Authenticator or recovery code")}" autocomplete="one-time-code" inputmode="text" aria-label="${t("Authentication code")}" required autofocus/>

            <input type="hidden" name="mfa_token" id="mfa_token" value="` + mfaToken + `" />

            <button id="log-in-button" type="submit" href="/">${t("Verify")}</button>

        </form>
    </div>
    `;

    var html2 = `
    <a style="font-size:0.75em;cursor:pointer;" data-on-click="backToLogin">${t("Back to log in")}</i>
    `;

    document.getElementById("action").innerHTML = html;
    document.getElementById("change_action").innerHTML = html2;
}

function send_mfa_code() {

    var mfa_token = document.getElementById("mfa_token").value;
    var mfa_code = document.getElementById("mfa_code").value;

    var form_obj = {
        "mfa_token" : mfa_token,
        "code" : mfa_code
    };

    var form_data = JSON.stringify(form_obj);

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
                    document.getElementById("mfa_code").value = "";
                } catch(e) {
                    console.log(e)
                }

            } else {

                // Second factor accepted; the SSO session is set. Resume the OAuth
                // flow (or go home) to obtain tokens.
                try {
                    sessionStorage.removeItem("mfa_token");
                } catch(e) {
                    console.log(e);
                }
                disable_login_button();
                redirectAfterLogin();

            }

        } else {
            info(t("Verifying code..."));
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "open/tokens/mfa");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.send(form_data);
    return false;
}

// After a successful login, return to the OAuth flow (the `next` URL set by
// /oauth/authorize) or the home page.
function redirectAfterLogin() {
    var next = "/";
    try {
        var url = new URL(window.location.href);
        // /oauth/authorize sets next to its own URL, but anyone can write a
        // /login?next=https://evil.example link, and following it would send a
        // freshly signed-in user straight to a look-alike page. Stay on this site.
        next = localPath(url.searchParams.get("next") || "/") || "/";
    } catch(e) {
        console.log(e);
    }
    window.location.href = next;
}

function clear_data() {
    try {
        document.getElementById("password").value = "";
    } catch(e) {
        console.log(e)
    }

    try {
        document.getElementById("password_repeat").value = "";
    } catch(e) {
        console.log(e)
    }
    
    try {
        document.getElementById("email").value = "";
    } catch(e) {
        console.log(e)
    }
}

function disable_login_button() {
    document.getElementById("log-in-button").disabled = true;
}

function reset_password_request(){

    var user_email = document.getElementById("email").value;

    var form_obj = { 
        "email" : user_email
    };

    var form_data = JSON.stringify(form_obj);

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error(t("Could not reach API."));
                clear_data();
                return;
            }
            
            if(result.error) {

                error(translateAPIMessage(result.error));
                clear_data();

            } else {

                // store jwt to cookie
                success(translateAPIMessage(result.message))

            }

        } else {
            info(t("Sending request..."));
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "open/users/reset");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.send(form_data);
    return false;
}

function reset_password(){

    var password = document.getElementById("password").value;
    var password_repeat = document.getElementById("password_repeat").value;
    var reset_code = document.getElementById("reset_code").value;

    var form_obj = { 
        "reset_code": reset_code,
        "password" : password,
        "password_repeat" : password_repeat
    };

    var form_data = JSON.stringify(form_obj);

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error(t("Could not reach API."));
                clear_data();
                return;
            }
            
            if(result.error) {

                error(translateAPIMessage(result.error));
                clear_data();

            } else {

                // store jwt to cookie
                success(translateAPIMessage(result.message))
                clear_data();
                action_login();

            }

        } else {
            info(t("Changing password..."));
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "open/users/password");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.send(form_data);
    return false;
}

function checkResetCode(resetCode){
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error(t("Could not reach API."));
                clear_data();
                return;
            }
            
            if(result.error) {
                error(translateAPIMessage(result.error));
                clear_data();
            } else {
                if(result.expired) {
                    error(t("Reset link has expired."))
                    action_login();
                } else {
                    action_resetpassword(resetCode);
                }
            }
        }
    };
    xhttp.withCredentials = true;
    // Encoded so a crafted code like "../../oidc/config" can't point this
    // request at another endpoint whose answer happens to look like success.
    xhttp.open("get", api_url + "open/users/reset/" + encodeURIComponent(resetCode));
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.send();
    return false;
}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    action_login,
    startOIDCLogin,
    action_newpassword,
    send_log_in,
    backToLogin,
    send_mfa_code,
    reset_password_request,
    reset_password,
});
