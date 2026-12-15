function load_page(result) {

    // Drop any in-memory access token: these pages render the logged-out view.
    clearAccessToken();

    if (!LOCAL_LOGIN_ENABLED) {
        load_page_oidc_only();
        return;
    }

    var html = `
                <div class="" id="forside">

                    <div class="module" id="news_feed">
                    </div>
                    
                    <div class="module">
                    
                        <div class="title">
                            ${t("Register")}
                        </div>

                        <div class="text-body">
                            ${t("Did you get an invitation?")}
                        </div>

                        <br>
                        <br>

                        <div class="action-block">
                            <form action="" class="icon-border" data-on-submit="send_registration">

                                <label id="form-input-icon" for="email"></label>
                                <input type="email" name="email" id="email" placeholder="${t("Email")}" required/>

                                <label id="form-input-icon" for="first_name"></label>
                                <input type="text" name="first_name" id="first_name" placeholder="${t("First name")}" required/>

                                <label id="form-input-icon" for="last_name"></label>
                                <input type="text" name="last_name" id="last_name" placeholder="${t("Last name")}" required/>

                                <label id="form-input-icon" for="password"></label>
                                <input type="password" name="password" id="password" placeholder="${t("Password")}" required/>

                                <label id="form-input-icon" for="password_repeat"></label>
                                <input type="password" name="password_repeat" id="password_repeat" placeholder="${t("Repeat the password")}" required/>

                                <label id="form-input-icon" for="invitation_code"></label>
                                <input type="text" name="invitation_code" id="invitation_code" placeholder="${t("Invitation code")}" required/>
                                
                                <input class="clickable" style="margin-top: 2em;" type="checkbox" id="confirm" name="confirm" value="confirm" required>
                                <label for="confirm" class="clickable"> ${t("I confirm that {appName} can store relevant information about me and that I am at least thirteen years of age.", {appName: `{{.appName}}`})}</label><br>

                                <button id="register-button" type="submit" href="/">${t("Register")}</button>

                            </form>
                        </div>
                        
                    </div>

                    <div class="module">
                        ${languagePickerHTML()}
                    </div>

                </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = t("Tell me more about yourself.");
    clearResponse();
    showLoggedOutMenu();
}

// OIDC-only instance: there's no self-registration; accounts come from the
// identity provider on first sign-in (or are linked by email).
function load_page_oidc_only() {
    var providerName = escapeHTML(OIDC_PROVIDER_NAME);

    document.getElementById('content').innerHTML = `
                <div class="" id="forside">
                    <div class="module">

                        <div class="title">
                            ${t("Register")}
                        </div>

                        <div class="text-body">
                            ${t("Accounts on this server are managed by {provider}. Log in with {provider} instead; if you're allowed access, your account is set up automatically or by an administrator.", {provider: providerName})}
                        </div>

                        <br>
                        <br>

                        <div class="action-block">
                            <button type="button" data-on-click="navigateTo" data-click-args="[&quot;/login&quot;]">${t("Go to login")}</button>
                        </div>

                    </div>
                </div>
    `;
    document.getElementById('card-header').innerHTML = t("Tell me more about yourself.");
    clearResponse();
    showLoggedOutMenu();
}

function send_registration() {

    var user_email = document.getElementById("email").value;
    var user_password = document.getElementById("password").value;
    var user_password_repeat = document.getElementById("password_repeat").value;
    var user_first_name = document.getElementById("first_name").value;
    var user_last_name = document.getElementById("last_name").value;
    var invitation_code = document.getElementById("invitation_code").value;

    var form_obj = {
        "email": user_email,
        "password": user_password,
        "password_repeat": user_password_repeat,
        "first_name": user_first_name,
        "last_name": user_last_name,
        "invite_code": invitation_code
    };

    var form_data = JSON.stringify(form_obj);

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function () {
        if (this.readyState == 4) {

            try {
                result = JSON.parse(this.responseText);
            } catch (e) {
                console.log(e + ' - Response: ' + this.responseText);
                error(t("Could not reach API."));
                clear_data();
                return;
            }

            if (result.error) {

                error(translateAPIMessage(result.error));
                clear_data();

            } else {

                success(t("{message} Redirecting to login...", {message: translateAPIMessage(result.message)}));
                window.setTimeout(function () {
                    navigateTo("/login");
                }, 1500);
                clear_data();
                disable_register_button();

            }

        } else {
            info(t("Registering..."));
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "open/users");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.send(form_data);
    return false;
}

function clear_data() {
    ["password", "password_repeat"].forEach(function(id) {
        var field = document.getElementById(id);
        if(field) {
            field.value = "";
        }
    });
}

function disable_register_button() {
    document.getElementById("register-button").disabled = true;
}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    send_registration,
});
