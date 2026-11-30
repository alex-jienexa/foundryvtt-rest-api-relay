package server

import (
    "context"
    "fmt"
    "net/http"
    "os"
    "strconv"
    "strings"
    "time"

    "github.com/rs/zerolog/log"
)

// startHeadlessWatchdog starts an in-process watchdog for one
// explicitly configured Foundry client.
func (s *Server) startHeadlessWatchdog(ctx context.Context) {
    if s.Headless == nil {
        return
    }

    if !strings.EqualFold(
        os.Getenv("HEADLESS_WATCHDOG_ENABLED"), "true",
    ) {
        log.Info().Msg("Headless watchdog disabled")
        return
    }

    clientID := strings.TrimSpace(
        os.Getenv("HEADLESS_WATCHDOG_CLIENT_ID"),
    )
    if clientID == "" {
        log.Error().Msg(
            "Headless watchdog: HEADLESS_WATCHDOG_CLIENT_ID is required",
        )
        return
    }

    interval := 30
    if raw := os.Getenv("HEADLESS_WATCHDOG_INTERVAL_SECONDS"); raw != "" {
        parsed, err := strconv.Atoi(raw)
        if err != nil || parsed < 10 || parsed > 300 {
            log.Error().Msg(
                "Invalid HEADLESS_WATCHDOG_INTERVAL_SECONDS",
            )
            return
        }
        interval = parsed
    }

    log.Info().
        Str("clientId", clientID).
        Int("intervalSeconds", interval).
        Msg("Starting Headless watchdog")

    go s.runHeadlessWatchdog(
        ctx,
        clientID,
        time.Duration(interval)*time.Second,
    )
}

func (s *Server) runHeadlessWatchdog(
    ctx context.Context,
    clientID string,
    interval time.Duration,
) {
    ticker := time.NewTicker(interval)
    defer ticker.Stop()

    backoff := interval
    nextAttempt := time.Time{}

    reconcile := func() {
        if s.ClientManager.GetClient(clientID) != nil {
            backoff = interval
            nextAttempt = time.Time{}
            return
        }

        if time.Now().Before(nextAttempt) {
            return
        }

        err := s.ensureHeadlessClient(ctx, clientID)
        if err != nil {
            log.Warn().
                Err(err).
                Str("clientId", clientID).
                Dur("nextRetry", backoff).
                Msg("Headless watchdog: recovery failed")

            nextAttempt = time.Now().Add(backoff)

            backoff *= 2
            if backoff > 5*time.Minute {
                backoff = 5 * time.Minute
            }
            return
        }

        backoff = interval
        nextAttempt = time.Time{}
    }

    // Do not wait for the first ticker.
    reconcile()

    for {
        select {
        case <-ctx.Done():
            log.Info().
                Str("clientId", clientID).
                Msg("Headless watchdog stopped")
            return

        case <-ticker.C:
            reconcile()
        }
    }
}

func (s *Server) ensureHeadlessClient(
    ctx context.Context,
    clientID string,
) error {
    // A real registered client is the source of truth.
    if s.ClientManager.GetClient(clientID) != nil {
        return nil
    }

    dbCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
    defer cancel()

    // Resolve the owner through the existing KnownClients record.
    known, err := s.db.KnownClientStore().
        FindAnyByClientID(dbCtx, clientID)
    if err != nil {
        return fmt.Errorf("find known client: %w", err)
    }
    if known == nil {
        return fmt.Errorf("client %s is not registered in KnownClients", clientID)
    }

    if !bool(known.AutoStartOnRemoteRequest) {
        return fmt.Errorf("AutoStart is disabled for client %s", clientID)
    }

    if !known.CredentialID.Valid {
        return fmt.Errorf("client %s has no assigned credential", clientID)
    }

    credential, err := s.db.CredentialStore().
        FindByID(dbCtx, known.CredentialID.Int64)
    if err != nil {
        return fmt.Errorf("load Foundry credential: %w", err)
    }
    if credential == nil || credential.UserID != known.UserID {
        return fmt.Errorf("assigned credential is missing or belongs to another user")
    }

    // Never launch Chrome while the Foundry server is unavailable.
    probeCtx, probeCancel := context.WithTimeout(ctx, 10*time.Second)
    defer probeCancel()

    req, err := http.NewRequestWithContext(
        probeCtx,
        http.MethodGet,
        credential.FoundryURL,
        nil,
    )
    if err != nil {
        return fmt.Errorf("create Foundry health request: %w", err)
    }

    httpClient := &http.Client{
        Timeout: 10 * time.Second,
    }

    response, err := httpClient.Do(req)
    if err != nil {
        return fmt.Errorf("Foundry is unreachable: %w", err)
    }
    response.Body.Close()

    if response.StatusCode >= 400 {
        return fmt.Errorf(
            "Foundry returned HTTP %d",
            response.StatusCode,
        )
    }

    log.Info().
        Str("clientId", clientID).
        Int64("userId", known.UserID).
        Msg("Foundry reachable; starting Headless")

    launchCtx, launchCancel := context.WithTimeout(
        ctx,
        3*time.Minute,
    )
    defer launchCancel()

    connectedID, err := s.Headless.AutoStartForKnownClient(
        launchCtx,
        known.UserID,
        clientID,
    )
    if err != nil {
        return fmt.Errorf("Headless auto-start: %w", err)
    }

    if connectedID != clientID {
        return fmt.Errorf(
            "unexpected connected client ID: got %s, expected %s",
            connectedID,
            clientID,
        )
    }

    if s.ClientManager.GetClient(clientID) == nil {
        return fmt.Errorf(
            "Headless launch returned success but client is not registered",
        )
    }

    log.Info().
        Str("clientId", clientID).
        Msg("Headless watchdog: client successfully recovered")

    return nil
}
