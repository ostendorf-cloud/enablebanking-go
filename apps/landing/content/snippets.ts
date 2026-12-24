// SPDX-License-Identifier: Apache-2.0

// The snippets of the page. Every one is a code block of the documentation, and
// tests/snippets.test.ts fails when the two differ.

/** The one way to install the module. */
export const install = 'go get github.com/ostendorf-cloud/enablebanking-go'

/** The function of the hero: every booked transaction of the last month. */
export const printBooked = `func printBooked(ctx context.Context, client *enablebanking.Client, uid string) error {
    req := enablebanking.TransactionsRequest{
        AccountUID: uid,
        DateFrom:   time.Now().AddDate(0, -1, 0),
    }
    for tx, err := range client.Transactions(ctx, req) {
        if err != nil {
            return err
        }
        if tx.IsBooked() {
            fmt.Println(tx.BookingDate.Format(time.DateOnly),
                tx.CreditDebitIndicator, tx.Amount.Value)
        }
    }
    return nil
}`
