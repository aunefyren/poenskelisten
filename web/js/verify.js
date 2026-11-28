function load_page(result) {

    if(result !== false) {

        try {
            var login_data = JSON.parse(result);

            if(login_data.error && login_data.error.toLowerCase().includes("you must verify your account")) {
                console.log("validate flow")
                load_verify_account();
                return;
            } else {
                console.log("front page redirect")
                console.log(result)
                // frontPageRedirect();
            }

            var email = login_data.data.email
            var first_name = login_data.data.first_name
            var last_name = login_data.data.last_name
            admin = login_data.data.admin;
        } catch {
            var email = ""
            var first_name = ""
            var last_name = ""
            admin = false;

            console.log("failed to parse response from validation API")
        }

        showAdminMenu(admin)

    } else {
        var login_data = false;
        var email = ""
        var first_name = ""
        var last_name = ""
        admin = false;
        console.log("no response from validation API")
    }

    var html = `
        <div class="" id="front-page">
            
            ...

        </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = t("Welcome to the frontpage!");
    clearResponse();

    if(result !== false) {

        showLoggedInMenu();
  
    } else {
        showLoggedOutMenu();
        document.getElementById('main-text').innerHTML = t("You need to login.");
        document.getElementById('log-in-button').style.display = 'inline-block';
    }
}

function load_verify_account() {

    var html = `
                <div class="" id="front-page">
                    
                    <div class="module">
                    
                        <div class="title">
                            {{.appName}}
                        </div>

                        <div class="text-body" style="text-align: center;">
                            ${t("You must verify your account by giving us the access code we e-mailed you.")}
                        </div>

                    </div>

                    <div class="module">

                        <form action="" class="icon-border" data-on-submit="verify_account">
                            <label for="email_code">${t("Code:")}</label><br>
                            <input type="text" name="email_code" id="email_code" placeholder="${t("Code")}" autocomplete="off" required />
                            <button id="verify-button" type="submit" href="/">${t("Verify")}</button>
                        </form>

                    </div>

                    <div class="module">
                        <a style="font-size:0.75em;cursor:pointer;" data-on-click="new_code">${t("Send me a new code!")}</i>
                    </div>

                </div>

    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = t("Robot or human?");
    clearResponse();
    showLoggedInMenu();
    document.getElementById('navbar').style.display = 'none';

}

function verify_account(){

    var email_code = document.getElementById("email_code").value;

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

                // Verified. Return to the app; the OAuth flow now succeeds.
                frontPageRedirect();

            }

        } else {
            info(t("Verifying account..."));
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "open/users/verify/" + email_code);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.send();
    return false;

}

function new_code(){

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

                success(translateAPIMessage(result.message))

            }

        } else {
            info(t("Sending new code..."));
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "open/users/verification");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.send();
    return false;

}

function frontPageRedirect() {

    window.location = '/'

}

// Functions this file's markup may invoke (see registerActions in actions.js).
registerActions({
    verify_account,
    new_code,
});
