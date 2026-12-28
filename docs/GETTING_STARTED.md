# Getting Started with Joltrin

This guide takes you from downloading the software to building your first application. (Joltrin was called SOP before v5, and some package and binary names still say SOP.)

## 1. Download and run the server

**Note for Go developers:** you do not need the server to use the library. Joltrin is a native Go library, so you can `go get` it (see [Developing with SOP](#3-developing-with-sop) below) and compile your application.

The Data Manager server and its UI are one file. Pick the one for your machine from the [latest release](https://github.com/SharedCode/joltrin/releases/latest), then make it executable and run it:

```bash
curl -fsSLO https://github.com/SharedCode/joltrin/releases/latest/download/sop-httpserver-darwin-arm64   # or darwin-amd64, linux-amd64, linux-arm64
chmod +x sop-httpserver-darwin-arm64
./sop-httpserver-darwin-arm64
```

On Windows, download `sop-httpserver-windows-amd64.exe` (or `-arm64.exe`) from the same page and run it from PowerShell. The download is about 50 MB, and the server was ready in under a second on a MacBook Air.

> **AI usage note:** to use the AI Copilot features, you must supply your own LLM API key (for example from Google AI Studio or OpenAI). The system does not come with a trial key. You can enter your key in the "Environment Configuration" after starting the server.

**Python, C# and Java** have their own packages on the release page, see [Developing with SOP](#3-developing-with-sop). The platform bundle, `sop-bundle-<os>-<arch>-<version>.tar.gz` (`.zip` on Windows, 140 to 230 MB), holds the server, the shared libraries and the source of each binding.

---

## 2. First Run & Setup

Once the server is running, open your browser to: **[http://localhost:8080](http://localhost:8080)**

### Quick Start (Demo)
For a step-by-step walkthrough of the **Setup Wizard** and features, please see the **[SOP Demo Walkthrough](DEMO_GUIDE.md)**.

### The Setup Wizard
On your first visit, you will see the **Setup Wizard**.

1.  **Database Engine**:
    *   **Standalone**: Best for local development. Data is stored in a local folder.
    *   **Clustered**: For distributed environments. Requires a Redis connection string.

2.  **Initialize Database**:
    *   **Populate Demo Data**: Check this box! It will create a sample E-commerce database (Users, Products, Orders) so you can explore the features immediately.

3.  Click **"Initialize Database"**.

### Explore the Data
*   **Browse Stores**: Click on "user", "product", or "order" in the sidebar to see the data.
*   **AI Copilot**: Click the chat icon (bottom-left). Try asking:
    *   *"Show me the top 5 most expensive products"*
    *   *"Find all users who live in New York"*

---

## 3. Developing with SOP

The library runs inside your program and reads and writes the store folder itself, so the server does not have to be running. There are packages for Go, Python, C# and Java.

### Go (Native)
1.  **Install**:
    ```bash
    go get github.com/sharedcode/joltrin/v5
    ```
2.  **Code**:
    ```go
    import (
        "context"
        "log"

        "github.com/sharedcode/joltrin/v5"
        "github.com/sharedcode/joltrin/v5/database"
    )

    func run(ctx context.Context) error {
        // Open Database (Standalone)
        opts, err := database.ValidateOptions(sop.DatabaseOptions{
            Type:          sop.Standalone,
            StoresFolders: []string{"./data"},
        })
        if err != nil {
            return err
        }

        // Transaction & Store
        tx, err := database.BeginTransaction(ctx, opts, sop.ForWriting)
        if err != nil {
            return err
        }
        // Roll back if anything below fails before Commit.
        defer tx.Rollback(ctx)

        store, err := database.NewBtree[string, string](ctx, opts, "users", tx, nil)
        if err != nil {
            return err
        }

        // Add Item
        if _, err := store.Add(ctx, "user_999", "Alice"); err != nil {
            return err
        }
        return tx.Commit(ctx)
    }

    func main() {
        if err := run(context.Background()); err != nil {
            log.Fatal(err)
        }
    }
    ```
3.  **Run**. `go mod tidy` adds the packages the code imports:
    ```bash
    go mod tidy
    go run .
    ```

### Python
1.  **Install**:
    Download `sop4py-<version>-py3-none-any.whl` from the [latest release](https://github.com/SharedCode/joltrin/releases/latest). If an older `sop4py` wheel is in the same folder, delete it first: with two, pip stops with `ResolutionImpossible`. Then:
    ```bash
    pip install ./sop4py-*.whl
    ```
2.  **Code** (`hello.py`, run it with `python hello.py`, it prints `Alice`):
    ```python
    from sop import Context, Item
    from sop.database import Database, DatabaseOptions, DatabaseType

    ctx = Context()
    db = Database(DatabaseOptions(stores_folders=["./data"], type=DatabaseType.Standalone))

    # Commits at the end of the block, rolls back if something in it fails.
    with db.begin_transaction(ctx) as tx:
        users = db.new_btree(ctx, "users", tx)
        users.add(ctx, Item(key="user_999", value="Alice"))

    with db.begin_transaction(ctx) as tx:
        users = db.open_btree(ctx, "users", tx)
        print(users.get_values(ctx, Item(key="user_999"))[0].value)
    ```

### C# / .NET
1.  **Install**:
    Download `Sop4CS.<version>.nupkg` from the [latest release](https://github.com/SharedCode/joltrin/releases/latest) into a folder named `pkgs`. In your project (.NET 8 or newer):
    ```bash
    dotnet nuget add source "$PWD/pkgs" --name joltrin
    dotnet add package Sop4CS
    ```
2.  **Code** (`Program.cs`, run it with `dotnet run`, it prints `Alice`):
    ```csharp
    using Sop;

    using var ctx = new Context();
    var db = new Database(new DatabaseOptions { StoresFolders = new() { "./data" }, Type = (int)DatabaseType.Standalone });

    // Leaving the block without Commit rolls back.
    using (var tx = db.BeginTransaction(ctx))
    {
        var users = db.NewBtree<string, string>(ctx, "users", tx);
        users.Add(ctx, "user_999", "Alice");
        tx.Commit();
    }

    using (var tx = db.BeginTransaction(ctx))
    {
        var users = db.OpenBtree<string, string>(ctx, "users", tx);
        Console.WriteLine(users.GetValues(ctx, "user_999")[0].Value);
        tx.Commit();
    }
    ```

### Java
1.  **Install** (Java 21 or newer):
    Download `sop4j-<version>.jar` from the [latest release](https://github.com/SharedCode/joltrin/releases/latest) and add it to your local Maven repository:
    ```bash
    mvn install:install-file -Dfile=sop4j-v5.21.1.jar
    ```
    Then in `pom.xml`. The version is the one in the file name, with the `v`:
    ```xml
    <dependency>
      <groupId>io.github.sharedcode</groupId>
      <artifactId>sop4j</artifactId>
      <version>v5.21.1</version>
    </dependency>
    ```
2.  **Code** (`src/main/java/App.java`, it prints `Alice`):
    ```java
    import com.sharedcode.sop.*;
    import java.util.List;

    public class App {
        public static void main(String[] args) throws SopException {
            DatabaseOptions opts = new DatabaseOptions();
            opts.stores_folders = List.of("./data");
            opts.type = DatabaseType.Standalone;

            try (Context ctx = new Context()) {
                Database db = new Database(opts);

                // Leaving the block without commit rolls back.
                try (Transaction tx = db.beginTransaction(ctx)) {
                    BTree<String, String> users = db.newBtree(ctx, "users", tx, null, String.class, String.class);
                    users.add("user_999", "Alice");
                    tx.commit();
                }

                try (Transaction tx = db.beginTransaction(ctx)) {
                    BTree<String, String> users = db.openBtree(ctx, "users", tx, String.class, String.class);
                    if (users.find("user_999")) {
                        System.out.println(users.getCurrentValue().value);
                    }
                    tx.commit();
                }
            }
        }
    }
    ```
3.  **Run**:
    ```bash
    mvn compile org.codehaus.mojo:exec-maven-plugin:3.5.0:java -Dexec.mainClass=App
    ```

---

## 4. Next Steps

*   **[Architecture Guide](ARCHITECTURE.md)**: Learn how SOP works under the hood.
*   **[Workflows](WORKFLOWS.md)**: Best practices for scaling from local dev to production swarms.
*   **[AI Copilot Guide](../ai/README.md)**: Learn how to build AI-powered applications with SOP.
