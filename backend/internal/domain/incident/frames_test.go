package incident

import (
	"slices"
	"testing"
)

const javaTrace = `java.lang.IllegalStateException: card 4111 declined
	at com.example.pay.PaymentService.charge(PaymentService.java:88)
	at com.example.pay.PaymentService.lambda$process$0(PaymentService.java:52)
	at com.example.pay.CheckoutController$$Lambda$412/0x0000000800c4b440.apply(Unknown Source)
	at java.base/java.util.Optional.map(Optional.java:260)
	at com.example.pay.CheckoutController.checkout(CheckoutController.java:31)
	at org.springframework.web.method.support.InvocableHandlerMethod.invoke(InvocableHandlerMethod.java:205)
Caused by: java.net.SocketTimeoutException: Read timed out
	at com.example.pay.GatewayClient.post(GatewayClient.java:40)`

const pythonTrace = `Traceback (most recent call last):
  File "/usr/lib/python3.12/socket.py", line 707, in readinto
    return self._sock.recv_into(b)
TimeoutError: timed out

The above exception was the direct cause of the following exception:

Traceback (most recent call last):
  File "/srv/app/api/views.py", line 40, in checkout
    result = charge(order)
  File "/srv/app/api/payments.py", line 12, in charge
    raise PaymentError(f"order {order.id} declined")
  File "/srv/app/.venv/lib/python3.12/site-packages/stripe/api.py", line 99, in request
    raise err
payments.PaymentError: order 42 declined`

const goTrace = `panic: runtime error: invalid memory address or nil pointer dereference
[signal SIGSEGV: segmentation violation code=0x1 addr=0x0 pc=0x6b1c2a]

goroutine 34 [running]:
github.com/acme/shop/payments.(*Service).Charge(0x0, {0x8a5f20, 0xc0001a2000})
	/build/payments/service.go:42 +0x2a
github.com/acme/shop/api.checkout({0x8a6e40, 0xc0002b0000}, 0xc0002c8000)
	/build/api/checkout.go:18 +0x75
net/http.HandlerFunc.ServeHTTP(0x0?, {0x8a6e40?, 0xc0002b0000?}, 0x0?)
	/usr/local/go/src/net/http/server.go:2220 +0x29
created by net/http.(*Server).Serve in goroutine 1
	/usr/local/go/src/net/http/server.go:3360 +0x485

goroutine 1 [IO wait]:
main.main()
	/build/main.go:10 +0x1d`

const nodeTrace = `TypeError: Cannot read properties of undefined (reading 'id')
    at chargeCard (/app/dist/payments.3f9a1c2b7d.js:14:22)
    at async Checkout.handle (/app/dist/checkout.js:33:5)
    at /app/dist/router.js:8:3
    at Layer.handle (/app/node_modules/express/lib/router/layer.js:95:5)
    at process.processTicksAndRejections (node:internal/process/task_queues:95:5)`

const dotnetTrace = `System.InvalidOperationException: Payment declined
   at Shop.Payments.PaymentService.Charge(Order order) in C:\src\Shop\Payments\PaymentService.cs:line 42
   at Shop.Api.CheckoutController.Post(CheckoutRequest request) in C:\src\Shop\Api\CheckoutController.cs:line 18
   at System.Threading.Tasks.Task.Execute()`

const rubyTrace = "app/services/payment.rb:12:in `charge'\napp/controllers/checkout_controller.rb:8:in `create'\n/usr/local/bundle/gems/actionpack-7.1.0/lib/abstract_controller/base.rb:224:in `process_action'"

const phpTrace = `#0 /var/www/src/Payment.php(31): Payment->charge()
#1 /var/www/src/Checkout.php(12): Checkout->submit()
#2 /var/www/vendor/laravel/framework/src/Pipeline.php(180): Pipeline->handle()`

func TestStackFramesReadsEachSupportedFormat(t *testing.T) {
	for name, test := range map[string]struct {
		stack string
		want  []string
	}{
		"java": {javaTrace, []string{
			"com.example.pay.PaymentService.charge", "com.example.pay.PaymentService.lambda$process$",
			"com.example.pay.CheckoutController$$Lambda.apply", "com.example.pay.CheckoutController.checkout",
			"org.springframework.web.method.support.InvocableHandlerMethod.invoke",
		}},
		"python": {pythonTrace, []string{"payments.py:charge", "views.py:checkout"}},
		"go":     {goTrace, []string{"service.go:github.com/acme/shop/payments.(*Service).Charge", "checkout.go:github.com/acme/shop/api.checkout"}},
		"node":   {nodeTrace, []string{"payments.<hex>.js:chargeCard", "checkout.js:Checkout.handle", "router.js"}},
		"dotnet": {dotnetTrace, []string{"Shop.Payments.PaymentService.Charge", "Shop.Api.CheckoutController.Post"}},
		"ruby":   {rubyTrace, []string{"payment.rb:charge", "checkout_controller.rb:create"}},
		"php":    {phpTrace, []string{"Payment.php:Payment->charge", "Checkout.php:Checkout->submit"}},
	} {
		if got := stackFrames(test.stack); !slices.Equal(got, test.want) {
			t.Errorf("%s frames = %q, want %q", name, got, test.want)
		}
	}
}

func TestStackFramesKeepsLibraryFramesWhenNothingElseIsThere(t *testing.T) {
	stack := "java.lang.NullPointerException\n\tat java.base/java.util.Objects.requireNonNull(Objects.java:209)\n\tat java.base/java.lang.Thread.run(Thread.java:833)"
	if got, want := stackFrames(stack), []string{"java.util.Objects.requireNonNull", "java.lang.Thread.run"}; !slices.Equal(got, want) {
		t.Fatalf("frames = %q, want %q", got, want)
	}
}

func TestStackFramesIgnoresTextWithoutFrames(t *testing.T) {
	for _, stack := range []string{"", "connection refused", "ERROR: payment declined\nretrying in 5s"} {
		if got := stackFrames(stack); len(got) != 0 {
			t.Fatalf("%q produced frames %q", stack, got)
		}
	}
}

func TestStackFramesKeepsTheCrashSiteFrames(t *testing.T) {
	stack := "Error: deep\n"
	for _, function := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		stack += "    at " + function + " (/app/x.js:1:1)\n"
	}
	if got := stackFrames(stack); len(got) != maxFingerprintFrames || got[0] != "x.js:a" || got[4] != "x.js:e" {
		t.Fatalf("frames = %q", got)
	}
}
